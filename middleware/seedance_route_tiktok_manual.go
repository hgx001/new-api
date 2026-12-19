package middleware

// sd-seedance-2.0fast 的**手动**改派（2026-12-19 老板口径）。
//
// 背景：`sd-seedance-2.0fast`（漫屋 ch20 的 TikTok Fast 档，¥0.10/秒）实测排队慢。
// 运营要求：能**人工选择**把它的单改派到同一渠道的 `sd-seedance-2.0`（TikTok 标准档）
// 或 `sd-seedance-2.0mini`（豆包 2.0 Mini，跨平台档），两条入口并存：
//
//	① 后台开关：seedanceroute_setting 的 tiktok_fast_reroute_enabled + _target
//	   打开后「所有」fast 请求都改派到 target（没配 target 则不改派）；
//	② 请求级参数：请求体 `metadata.route_target`（或顶层同名）
//	   逐单覆盖开关的默认目标；总开关关掉时**任何**路由参数都不生效
//	   （运营必须能一手停掉整条链路）。
//
// 与既有自动规则的差异：那批（规则一到十）靠「时长 / 比例 / 素材」自动命中，
// 本文件只看源模型 + 人工选择。所以它必须排在所有自动规则**之前** ——
// 人工点选的链路不能被自动规则改写。
//
// 计费不动：改派后仍按客户请求的源模型 `sd-seedance-2.0fast` 计费
// （applyRewrittenBody 写 ContextKeyRouteOriginModel；秒数由路由层钉死，
// 因为跨平台目标的 adaptor 计费口径不同，漏记会按 1 秒收费）。
//
// 跳过条件（任一命中都放行原请求，绝不“带病改派”）：
//
//	· 源模型不是 sd-seedance-2.0fast；
//	· 总开关关闭，或（开关开但没配目标且请求没带合法 route_target）；
//	· 已被前置规则改派过（RouteOriginModel 已写且不等于源模型）；
//	· 请求不是 application/json，或路径是 /remix；
//	· 没传时长 / 时长越界 / 时长不是整数（TikTok 档 4–15 秒，不做就近吸附）；
//	· 显式传了非 9:16 比例或非 720P 分辨率（源档硬约束，留在源链路 fail-loud）；
//	· 带首尾帧、带参考视频 / 参考音频（目标档（尤其豆包 Mini）只有纯文本与
//	  参考图语义，搬不过去就是静默丢素材）；
//	· 参考图超过 9 张（TikTok 与 Mini 的上限都是 9，超限在源链路本来能跑）；
//	· 参考图不是公网 http(s) 直链（目标只收直链，data URI 必被拒）；
//	· 目标模型在当前分组没有可用渠道。

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"

	"github.com/gin-gonic/gin"
)

const (
	// tiktokFastRerouteMinSeconds / MaxSeconds：TikTok 2.0 两档与豆包 Mini 的共同时长窗口。
	tiktokFastRerouteMinSeconds = 4
	tiktokFastRerouteMaxSeconds = 15
	// tiktokFastRerouteMaxImages：TikTok 与 豆包 Mini 的参考图上限（均为 9 张）。
	tiktokFastRerouteMaxImages = 9
	// tiktokFastRerouteDeliveryRatio：TikTok 档成片固定 9:16（官网没有画幅控件），
	// 改派到跨平台目标时必须显式钉住，否则目标会按自己的出厂档（豆包 auto）出片。
	tiktokFastRerouteDeliveryRatio = "9:16"
	// tiktokFastRerouteDeliveryResolution：源档唯一可交付的分辨率档。
	// Mini 档支持 480p/720p 两档，这里统一按源档的 720p 交付，画质不降。
	tiktokFastRerouteDeliveryResolution = "720P"
)

// requestedTiktokFastRerouteTarget 读出请求级的改派目标（metadata 内优先，顶层兜底）。
//
// 为什么两处都读：服务端收到的 body 形态由客户端决定，ArcReel 转发的请求把自定义
// 参数放在 metadata，而部分接入方直接写在顶层。两处都读等于两种写法都能用，
// 非法值一律被 Normalize 过滤成空串（不会把乱写的东西发给上游）。
func requestedTiktokFastRerouteTarget(body map[string]interface{}) string {
	field := seedanceroute_setting.TiktokFastRerouteRequestField
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		if raw, ok := metadata[field].(string); ok && strings.TrimSpace(raw) != "" {
			return raw
		}
	}
	if raw, ok := body[field].(string); ok {
		return raw
	}
	return ""
}

// tryTiktokFastReroute 把手动选择的目标档写进请求体。
//
// 返回 true = 已改派（调用方直接 c.Next() 并 return）。
func tryTiktokFastReroute(c *gin.Context, body map[string]interface{}, requestedModel string) bool {
	sourceModel := strings.TrimSpace(requestedModel)
	if !seedanceroute_setting.IsTiktokFastRerouteSource(sourceModel) {
		return false
	}

	// 已被前置规则改派过（计费原点与请求模型不同）→ 人工改派不再覆盖它：
	// 前置规则已经做过素材/参数的转换，这里再改一次既可能丢素材，
	// 也会让「谁最后决定了链路」变得不可解释。
	if origin := RouteOriginModel(c); origin != "" && !strings.EqualFold(origin, sourceModel) {
		return false
	}

	target := seedanceroute_setting.ResolveTiktokFastRerouteTarget(requestedTiktokFastRerouteTarget(body))
	if target == "" {
		return false
	}
	if strings.EqualFold(target, sourceModel) {
		return false
	}

	seconds, hasSeconds := extractRequestSeconds(body)
	if !hasSeconds || seconds <= 0 {
		// 没传时长不改派：目标档按秒计价，缺秒数只能靠各自缺省值，
		// 「按一档的缺省卖、用另一档的缺省跑」是静默改档。
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：请求未指定时长", target))
		return false
	}
	if seconds < tiktokFastRerouteMinSeconds || seconds > tiktokFastRerouteMaxSeconds {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：时长 %d 秒超出 %d-%d 秒（不做吸附）",
			target, seconds, tiktokFastRerouteMinSeconds, tiktokFastRerouteMaxSeconds))
		return false
	}
	// 源 adaptor 的 parseFlexibleInt 只收整数（5.9 / "5.9" 会 400 invalid_duration）。
	// extractRequestSeconds 会把 5.9 截成 5 —— 不挡的话改派后会被静默接成 5 秒。
	if !explicitSecondsIntegral(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：时长不是整数，留在源链路 fail-loud", target))
		return false
	}

	// 源档（TikTok fast）对比例/分辨率有硬约束（固定 9:16 / 720P，见 manwu
	// rejectFields）：客户端显式传了别的值，留在源链路让 adaptor 照旧 400
	// （fail-loud）。改派后我们会钉死交付参数，直接放行等于把一个本该报错的
	// 请求静默改成「9:16 + 720P」交付 —— 客户要 16:9 却拿到 9:16。
	if raw, ok := explicitRequestRatioText(body); ok {
		if normalizeRatioText(raw) != tiktokFastRerouteDeliveryRatio {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由跳过 sd-seedance-2.0fast → %s：请求显式指定比例 %q（源档只支持 %s）",
				target, raw, tiktokFastRerouteDeliveryRatio))
			return false
		}
	}
	if raw, ok := body["resolution"].(string); ok {
		if trimmed := strings.TrimSpace(raw); trimmed != "" && !strings.EqualFold(trimmed, tiktokFastRerouteDeliveryResolution) {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由跳过 sd-seedance-2.0fast → %s：请求显式指定分辨率 %q（源档只支持 %s）",
				target, raw, tiktokFastRerouteDeliveryResolution))
			return false
		}
	}

	if hasFrameMedia(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：请求带首尾帧，目标档没有该语义", target))
		return false
	}
	if requestHasReferenceAudioVideo(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：请求带参考视频/音频，目标档只接参考图", target))
		return false
	}

	images, unsupported := collectReferenceImagesInternal(body, false, true)
	if unsupported {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：参考素材无法安全转换", target))
		return false
	}
	if len(images) > tiktokFastRerouteMaxImages {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：参考图 %d 张超过该链路上限 %d 张",
			target, len(images), tiktokFastRerouteMaxImages))
		return false
	}

	if !channelAvailabilityProbe(c, target) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：目标在当前分组下没有可用渠道", target))
		return false
	}

	// 重写请求体：只换 model + 钉交付参数 + 把参考图抬到目标 adaptor 的读口。
	//
	// 为什么素材要重抬：源链路（TikTok 档）与目标档都是漫屋 adaptor，但客户端
	// 把图放进 metadata.media（ArcReel 形态）时 manwu 只读顶层 input_reference
	// / images 等别名 —— 整块透传等于 `source=<none> count=0`，Worker 判
	// 「图生视频至少需要 1 张参考图」，任务在受理之后失败（2026-11-25 事故同型）。
	rewritten := make(map[string]interface{}, len(body)+4)
	for key, value := range body {
		switch key {
		case "model", "metadata":
			continue
		case "media", "images", "image", "input_reference", "reference_images",
			"reference_image", "image_url", "image_urls", "imageUrl", "imageUrls",
			"referenceImage", "referenceImages", "input_images", "inputImages",
			"inputReference",
			// 交付参数类：比例/分辨率/时长由本函数钉死，源字段留着会与钉死值打架
			// （豆包链路 SizeFirst：size="16:9" 会压过顶层 ratio；aspect_ratio 同理）。
			"size", "aspect_ratio", "aspectRatio", "ratio", "resolution", "duration", "seconds":
			continue
		}
		rewritten[key] = value
	}
	rewritten["model"] = target
	rewritten["ratio"] = tiktokFastRerouteDeliveryRatio
	rewritten["resolution"] = tiktokFastRerouteDeliveryResolution
	rewritten["seconds"] = strconv.Itoa(seconds)
	if len(images) > 0 {
		rewritten["input_reference"] = images
	}

	if !applyRewrittenBody(c, rewritten, sourceModel) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 sd-seedance-2.0fast → %s：请求体重写失败", target))
		return false
	}
	// 计费按源模型：TikTok 档只有 720P 一档、mini 也是单档价，两者都没有分辨率
	// 差价 —— 不记 size 倍率（1.0），只把秒数钉进 context。
	// ⚠️ 不要复用 youzanwan3.RouteBillingSizeRatio：未知模型会落到 wan3.0-video
	// 的动态倍率分支，将来那个键一旦配上非 1.0 就会把 fast 单乘歪。
	setRouteBillingContext(c, seconds, 0)

	logger.LogInfo(c, fmt.Sprintf(
		"手动路由：sd-seedance-2.0fast → %s（%d 秒 / %s / 参考图 %d 张，来源 %s）",
		target, seconds, tiktokFastRerouteDeliveryResolution, len(images), routeTargetSource(body)))
	return true
}

// explicitRequestRatioText 读请求顶层**显式声明**的比例（不含从像素尺寸推断）。
//
// 只用顶层两个字段（ratio / aspect_ratio）：manwu 的 TikTok 分支 rejectFields
// 也只查这两个，metadata 里的比例源链路根本不读 —— 口径必须与源一致。
func explicitRequestRatioText(body map[string]interface{}) (string, bool) {
	for _, key := range []string{"ratio", "aspect_ratio"} {
		if raw, ok := body[key].(string); ok {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

// explicitSecondsIntegral 检查请求里显式传的时长是否本来就是整数（与源
// adaptor 的 parseFlexibleInt 同口径：5.9 / "5.9" 在源链路是 400）。
// 扫描顺序同 extractRequestSeconds：duration → seconds → metadata 同名。
func explicitSecondsIntegral(body map[string]interface{}) bool {
	check := func(value interface{}) (integral bool, found bool) {
		switch typed := value.(type) {
		case float64:
			return typed == math.Trunc(typed), true
		case int:
			return true, true
		case string:
			trimmed := strings.TrimSpace(typed)
			if trimmed == "" {
				return true, false
			}
			_, err := strconv.Atoi(trimmed)
			return err == nil, true
		}
		return true, false
	}
	for _, value := range []interface{}{body["duration"], body["seconds"]} {
		if integral, found := check(value); found {
			return integral
		}
	}
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		for _, value := range []interface{}{metadata["duration"], metadata["seconds"]} {
			if integral, found := check(value); found {
				return integral
			}
		}
	}
	return true
}

// routeTargetSource 说明这次改派的目标是「请求级指定」还是「后台默认」，
// 只用于日志：排查时一眼能分清「是运营改了开关」还是「某个客户端自己传了参数」。
func routeTargetSource(body map[string]interface{}) string {
	if strings.TrimSpace(requestedTiktokFastRerouteTarget(body)) != "" {
		return "请求参数"
	}
	return "后台开关"
}
