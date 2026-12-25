package middleware

// seedance2.5-特惠 的**手动优先**路由（2026-12-25 老板口径）。
//
// 与 TikTok fast 手动改派（seedance_route_tiktok_manual.go）同一模式：
//
//	① 后台开关：promo25_manual_enabled + promo25_manual_target
//	   打开后，seedance2.5-特惠 的请求优先改派到选定模型；
//	② 请求级参数：metadata.route_target（或顶层 route_target）逐单覆盖默认目标；
//	   总开关关掉时请求级参数也不生效。
//
// 优先级：排在所有自动规则、规则八全量兜底、常驻改派（promo_resident_model）之前 ——
// 人工点选的链路不能被自动规则改写。
//
// 2026-12-25 第二次收敛后的白名单只有 3 个目标：
//
//	seedance-2.6-flash-m1（默认）—— MegaAI ch33，4–30 秒 / 480p~1080p / 图 10 视频 5 音频 5
//	z-seedance-2.6               —— 有赞 ch17 常驻（复用常驻改派实现）
//	seedance2.5-特惠（原链路）     —— 有赞 ch17 mw-sd2.5-flash，跳过常驻改派
//
// 计费不动：改派后仍按客户请求的源模型计费（applyRewrittenBody 写 RouteOriginModel；
// 秒数与 720P 交付倍率按源模型口径钉死，避免目标按档位倍率把单价乘歪）。
//
// 失败原则（与既有路由一致）：目标物理能力接不住（时长越界、1080P、画幅不在目标
// 白名单、素材不兼容、目标无可用渠道）时，返回 false 继续走原有规则 ——
// 绝不带病改派，也不挡客户。

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// seedance-2.6-flash-m1（MegaAI）的物理能力口径。
//
// 与 relay/channel/task/megabyai/constants.go 的 seedance26FlashM1* 常量对齐
//（middleware 不 import 渠道包，数值在单测里锁住）。
const (
	promo25M1MaxSeconds     = 30
	promo25M1MaxImages      = 10
	promo25M1MaxVideos      = 5
	promo25M1MaxAudios      = 5
	promo25M1DeliveryTier   = "720p"
	promo25M1MinSourceLimit = 5 // 特惠源商品对客售卖下界 5 秒，不因改派放宽
)

// tryPromo25ManualRoute 处理 seedance2.5-特惠 的手动优先改派。
//
// 返回 true = 已接管（调用方直接 c.Next() 并 return，不再执行后续自动规则）。
// 特别地：当手动目标 = 源模型自身（留原链路）且源链路有可用渠道时，不改写 body，
// 返回 true 以**跳过常驻改派（z-seedance-2.6）**，让请求走原生 mw-sd2.5-flash。
func tryPromo25ManualRoute(c *gin.Context, body map[string]interface{}, billingOriginModel string) bool {
	modelName, _ := body["model"].(string)
	sourceModel := strings.TrimSpace(modelName)
	if !seedanceroute_setting.IsPromo25ManualSource(sourceModel) {
		return false
	}

	// 请求级 route_target 与 TikTok 手动改派同名同字段（各自白名单隔离，互不干扰）。
	target := seedanceroute_setting.ResolvePromo25ManualTarget(requestedTiktokFastRerouteTarget(body))
	if target == "" {
		return false
	}

	if strings.EqualFold(target, sourceModel) {
		// 手动选「原链路」：确认源渠道可用后直接放行，并短路常驻改派等后续规则。
		if !channelAvailabilityProbe(c, sourceModel) {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由：%s 手动指定留原链路，但源链路当前无可用渠道，转由后续规则兜底", sourceModel))
			return false
		}
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由：2.5 特惠手动指定留在源链路 %s（来源 %s），跳过常驻改派与其它自动规则",
			sourceModel, promo25RouteTargetSource(body)))
		return true
	}

	switch target {
	case seedanceroute_setting.Promo25ManualTargetSeedance26M1:
		return tryPromo25ManualSeedance26M1Route(c, body, sourceModel, billingOriginModel)
	case seedanceroute_setting.PromoResidentZSeedance26Model:
		// 有赞契约目标：完全复用常驻改派的闸门、改写与源模型计费口径。
		return reroutePromoToResidentTarget(c, body, sourceModel, billingOriginModel, target, true)
	}
	return false
}

// tryPromo25ManualSeedance26M1Route 把特惠请求手动改派到 MegaAI 的 seedance-2.6-flash-m1。
//
// 改写契约（与 MegaAI 统一参数入口对齐）：
//   - model → seedance-2.6-flash-m1（MegaAI 适配器按统一参数契约翻译成上游提交体）；
//   - duration 显式落整数秒（m1 按秒计费，缺时长会被 adaptor 本地 400）；
//   - resolution 钉 720p（特惠对客恒定交付 720P，不能让目标按 480p 默认档出片）；
//   - metadata 里的 ratio/resolution/duration/seconds 摘掉，避免盖过顶层归一结果；
//   - 其余字段（prompt / 素材 / seed 等）原样保留，由 MegaAI 适配器统一收集素材。
//
// 计费：size 倍率按源模型 720P 口径覆盖（m1 自己的 720p 倍率 1.4286 不能把
// 特惠 ¥0.20/秒 乘成 ¥0.2857/秒）；seconds 不在这里写死 —— m1 适配器自己会算
// 「生成秒数 + 参考视频总时长」，与特惠源链路同口径，写死会漏掉参考视频秒数。
func tryPromo25ManualSeedance26M1Route(
	c *gin.Context,
	body map[string]interface{},
	sourceModel string,
	billingOriginModel string,
) bool {
	target := seedanceroute_setting.Promo25ManualTargetSeedance26M1

	// 1080P：源链路不支持（会 fail-loud），不替它降档交付。
	if sourceResolutionTier(body) == "1080P" {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：请求指定 1080P（特惠只交付 720P，保持源链路 fail-loud）",
			sourceModel, target))
		return false
	}

	// 画幅：m1 支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9；auto / adaptive 不接
	//（不认的档位名会被上游静默回落 16:9，宁可不改派）。
	if ratio, hasRatio := resolveRequestRatio(body); hasRatio {
		if !promoResidentZSeedance26Ratios[ratio] {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由跳过 %s → %s：画幅 %s 不在目标支持列表内，保持源链路",
				sourceModel, target, ratio))
			return false
		}
	}
	// size 字段里直接写比例（如 "9:16"）的写法：resolveRequestRatio 只按 WxH 推比例，
	// 这里补判一次，避免不支持的画幅借 size 字段漏进目标。
	sizeCandidates := make([]string, 0, 2)
	if rawSize, ok := body["size"].(string); ok {
		sizeCandidates = append(sizeCandidates, rawSize)
	}
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		if rawSize, ok := metadata["size"].(string); ok {
			sizeCandidates = append(sizeCandidates, rawSize)
		}
	}
	for _, rawSize := range sizeCandidates {
		if ratio := normalizeRatioText(rawSize); ratio != "" && !promoResidentZSeedance26Ratios[ratio] {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由跳过 %s → %s：画幅 %s 不在目标支持列表内，保持源链路",
				sourceModel, target, ratio))
			return false
		}
	}
	if slotRatio, isSlotRatio := promoResidentSlotRatioName(body); isSlotRatio {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：画幅档位名 %s 不被目标支持（会静默回落 16:9），保持源链路",
			sourceModel, target, slotRatio))
		return false
	}

	// 首尾帧：MegaAI 适配器把 first_frame / last_frame 统一折进 referenceImages
	//（「首张图即首帧」），尾帧语义会丢；源链路 mw-sd2.5-flash 原生支持首尾帧，
	// 带帧请求留在源链路，不降级。
	if hasFrameMedia(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：请求带首尾帧，目标不保留尾帧语义，保持源链路",
			sourceModel, target))
		return false
	}

	// 时长：必须是整数、且不越界（特惠源商品 5–30 秒，m1 4–30 秒，取交集 5–30）。
	if !explicitSecondsIntegral(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：时长不是整数，保持源链路 fail-loud", sourceModel, target))
		return false
	}
	seconds, hasSeconds := extractRequestSeconds(body)
	if !hasSeconds || seconds <= 0 {
		seconds = promoResidentDefaultSeconds
	}
	if seconds < promo25M1MinSourceLimit || seconds > promo25M1MaxSeconds {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：时长 %d 秒超出目标可承接窗口（%d–%d 秒）",
			sourceModel, target, seconds, promo25M1MinSourceLimit, promo25M1MaxSeconds))
		return false
	}

	// 素材：数量与协议按 m1 能力表校验（图 ≤10 / 视频 ≤5 / 音频 ≤5、只收公网 http(s)）。
	// 不通过就留在源链路（源链路有赞的上限更宽，带病改派会被 MegaAI 本地 400）。
	if !promo25M1MediaSupported(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：素材数量或协议超出目标能力（图≤%d/视频≤%d/音频≤%d，仅 http(s)）",
			sourceModel, target, promo25M1MaxImages, promo25M1MaxVideos, promo25M1MaxAudios))
		return false
	}

	// 目标渠道可用性：改派后 distributor 只会按目标模型选渠道，没渠道会直接 503。
	if !channelAvailabilityProbe(c, target) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：目标在当前分组下没有可用渠道", sourceModel, target))
		return false
	}

	rewritten := make(map[string]interface{}, len(body)+3)
	for key, value := range body {
		if key == "model" {
			continue
		}
		rewritten[key] = value
	}
	rewritten["model"] = target
	rewritten["duration"] = seconds
	delete(rewritten, "seconds")
	delete(rewritten, "aspect_ratio")
	rewritten["resolution"] = promo25M1DeliveryTier
	if ratio, hasRatio := resolveRequestRatio(body); hasRatio {
		rewritten["ratio"] = ratio
	}
	// metadata 必须**克隆**后再摘键：直接改原 map 会污染 body（调用方与日志还要用）。
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		cloned := make(map[string]interface{}, len(metadata))
		for key, value := range metadata {
			cloned[key] = value
		}
		delete(cloned, "ratio")
		delete(cloned, "aspect_ratio")
		delete(cloned, "resolution")
		delete(cloned, "duration")
		delete(cloned, "seconds")
		rewritten["metadata"] = cloned
	}

	if !applyRewrittenBody(c, rewritten, billingOriginModel) {
		return false
	}
	// 计费按源模型 720P 口径覆盖 size 倍率；秒数交给 m1 adaptor 算
	//（生成 + 参考视频，与特惠源链路同口径）。
	setRouteBillingContext(c, 0, sourceModelSizeRatio(sourceModel, promoResidentDeliveryResolution))
	logger.LogInfo(c, fmt.Sprintf(
		"手动路由：2.5 特惠手动优先，改派 %s → %s（MegaAI，%d 秒，交付 720P，来源 %s，计费仍按 %s）",
		sourceModel, target, seconds, promo25RouteTargetSource(body), billingOriginModel))
	return true
}

// promo25M1MediaSupported 按 MegaAI 适配器的素材收集口径检查数量与协议。
//
// 与 relay/channel/task/megabyai 的 buildMegabyaiMedia 同序同源：
// 顶层 media（为空时回落 metadata.media / metadata.input.media）→ images / image
// → audios / audio → videos / video；类型只认 reference_image / first_frame /
// last_frame / image、reference_video / video、reference_audio / audio。
// 任一 URL 不是公网 http(s) 直接判不支持（data URI 改派过去必 400）。
func promo25M1MediaSupported(body map[string]interface{}) bool {
	raw, err := common.Marshal(body)
	if err != nil {
		return false
	}
	var req relaycommon.TaskSubmitReq
	if err := common.Unmarshal(raw, &req); err != nil {
		return false
	}

	media := req.Media
	if len(media) == 0 && req.Metadata != nil {
		rawMedia, ok := req.Metadata["media"]
		if !ok {
			if input, inputOK := req.Metadata["input"].(map[string]interface{}); inputOK {
				rawMedia, ok = input["media"]
			}
		}
		if ok && rawMedia != nil {
			encoded, err := common.Marshal(rawMedia)
			if err != nil {
				return false
			}
			var parsed []relaycommon.TaskMedia
			if err := common.Unmarshal(encoded, &parsed); err != nil {
				return false
			}
			media = parsed
		}
	}

	images, videos, audios := 0, 0, 0
	add := func(kind, rawURL string) bool {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			return true
		}
		lower := strings.ToLower(rawURL)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			return false
		}
		switch strings.TrimSpace(kind) {
		case "reference_image", "first_frame", "last_frame", "image":
			images++
		case "reference_video", "video":
			videos++
		case "reference_audio", "audio":
			audios++
		default:
			return false
		}
		return true
	}

	for _, item := range media {
		if !add(item.Type, item.URL) {
			return false
		}
	}
	for _, url := range req.Images {
		if !add("reference_image", url) {
			return false
		}
	}
	if !add("reference_image", req.Image) {
		return false
	}
	for _, url := range req.Audios {
		if !add("reference_audio", url) {
			return false
		}
	}
	if !add("reference_audio", req.Audio) {
		return false
	}
	for _, url := range req.Videos {
		if !add("reference_video", url) {
			return false
		}
	}
	if !add("reference_video", req.Video) {
		return false
	}
	return images <= promo25M1MaxImages && videos <= promo25M1MaxVideos && audios <= promo25M1MaxAudios
}

// promo25RouteTargetSource 标注本次手动目标来自「请求参数」还是「后台开关」（仅日志用）。
func promo25RouteTargetSource(body map[string]interface{}) string {
	if strings.TrimSpace(requestedTiktokFastRerouteTarget(body)) != "" {
		return "请求参数"
	}
	return "后台开关"
}
