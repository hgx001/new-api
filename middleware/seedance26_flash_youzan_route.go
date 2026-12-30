package middleware

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// Seedance26FlashYouzanRoute 把 `seedance-2.6-flash` 的 720P / 1080P 请求
// 优先改派到有赞 `z-seedance-2.6`（ch17，上游 o-seedance-2.6-flash，
// 上游 720p ¥0.079/秒、1080p ¥0.354/秒，参考视频秒数并入）。
//
// 480P / 未指定分辨率留在 MegaAI `seedance-2.6-flash-m1`（有赞没有 480P 档）。
// 改派只带 RouteOriginModel，对客模型名、价格与计费口径都保持源模型不变。
// 任何不确定的画幅 / 素材 / 已被前置路由改派过的请求一律放行原链路，
// 绝不挡客户，也不做二次兜底（2026-12-28 用户口径）。
func Seedance26FlashYouzanRoute() func(c *gin.Context) {
	return func(c *gin.Context) {
		if !seedanceroute_setting.IsSeedance26FlashYouzanPreferred() {
			return // 有赞优先开关关闭：720P/1080P 也留在 MegaAI m1
		}
		target := seedanceroute_setting.ResolveSeedance26FlashTarget()
		if target == "" {
			return
		}
		if RouteOriginModel(c) != "" {
			return
		}
		body, ok := readJSONRequestBody(c)
		if !ok {
			return
		}
		modelName, _ := body["model"].(string)
		if strings.TrimSpace(modelName) != seedanceroute_setting.Seedance26FlashModel {
			return
		}
		tier := sourceResolutionTier(body)
		if tier != "720P" && tier != "1080P" {
			return // 480P 或空档（缺省 480P）留 m1
		}
		// 有赞 720P 特惠档只能接 720P；1080P 不降到特惠，留主链路规则。
		if target == seedanceroute_setting.Seedance26FlashYouzanPromoModel && tier != "720P" {
			return
		}
		if !seedance26YouzanRatioSupported(body) {
			return
		}
		if !seedance26YouzanMediaSupported(body) {
			return
		}
		body["model"] = target
		// 有赞 z-seedance-2.6 的上游枚举只认小写 720p / 1080p；
		// 顶层与 metadata 里的档位写法一并归一，像素尺寸（1280x720）保持原样交给 adaptor。
		seedance26YouzanLowerResolution(body)
		if applyRewrittenBody(c, body, seedanceroute_setting.Seedance26FlashModel) {
			logger.LogInfo(c, fmt.Sprintf("主力改派 %s → %s：%s 走有赞（480P 留 m1）",
				seedanceroute_setting.Seedance26FlashModel, target, tier))
		}
	}
}

func seedance26YouzanRatioSupported(body map[string]interface{}) bool {
	// 显式写了 adaptive / auto 等有赞不认的画幅名时直接放行原链路
	// （normalizeRatioText 会把它们归一成空串，resolveRequestRatio 看不到）。
	containers := []map[string]interface{}{body}
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		containers = append(containers, metadata)
	}
	for _, m := range containers {
		for _, key := range []string{"ratio", "aspect_ratio"} {
			if raw, ok := m[key].(string); ok && strings.TrimSpace(raw) != "" {
				if !promoResidentZSeedance26Ratios[normalizeRatioText(raw)] {
					return false
				}
			}
		}
	}
	if ratio, hasRatio := resolveRequestRatio(body); hasRatio {
		if !promoResidentZSeedance26Ratios[ratio] {
			return false
		}
	}
	// size 字段里直接写比例（如 "9:16"）的写法补判一次。
	candidates := make([]string, 0, 2)
	if rawSize, ok := body["size"].(string); ok {
		candidates = append(candidates, rawSize)
	}
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		if rawSize, ok := metadata["size"].(string); ok {
			candidates = append(candidates, rawSize)
		}
	}
	for _, rawSize := range candidates {
		if ratio := normalizeRatioText(rawSize); ratio != "" && !promoResidentZSeedance26Ratios[ratio] {
			return false
		}
	}
	return true
}

func seedance26YouzanLowerResolution(body map[string]interface{}) {
	lower := func(raw string) string {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "720", "720p":
			return "720p"
		case "1080", "1080p":
			return "1080p"
		default:
			return ""
		}
	}
	if raw, ok := body["resolution"].(string); ok {
		if v := lower(raw); v != "" {
			body["resolution"] = v
		}
	}
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		if raw, ok := metadata["resolution"].(string); ok {
			if v := lower(raw); v != "" {
				metadata["resolution"] = v
			}
		}
	}
}

// seedance26YouzanMediaSupported 保守判定素材是否在有赞 z-seedance-2.6 的能力内
// （10 图 / 5 视频 / 5 音频，不支持首尾帧）。不确定就返回 false 放行原链路。
func seedance26YouzanMediaSupported(body map[string]interface{}) bool {
	if hasFrameMedia(body) || hasLastFrameMedia(body) {
		return false
	}
	images, videos, audios := 0, 0, 0
	for _, item := range collectMediaItems(body) {
		switch strings.TrimSpace(item.Type) {
		case "reference_image", "image":
			images++
		case "reference_video", "video":
			videos++
		case "reference_audio", "audio":
			audios++
		default:
			return false
		}
	}
	countFlat := func(key string) int {
		switch v := body[key].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return 1
			}
		case []interface{}:
			return len(v)
		}
		return 0
	}
	images += countFlat("images") + countFlat("image")
	videos += countFlat("videos")
	audios += countFlat("audios") + countFlat("audio")
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		if _, ok := metadata["first_frame"]; ok {
			return false
		}
		if _, ok := metadata["last_frame"]; ok {
			return false
		}
	}
	return images <= 10 && videos <= 5 && audios <= 5
}
