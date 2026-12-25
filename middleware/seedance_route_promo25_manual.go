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
// 计费不动：改派后仍按客户请求的源模型计费（applyRewrittenBody 写 RouteOriginModel；
// 秒数与 720P 交付倍率按源模型口径钉死，避免目标按次/档位倍率把单价乘歪）。
//
// 失败原则（与既有路由一致）：目标物理能力接不住（时长越界、1080P、素材不兼容、
// 画幅不在目标白名单、豆包链路总开关已关、目标无可用渠道）时，返回 false 继续走
// 原有规则 —— 绝不带病改派，也不挡客户。

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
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

	switch strings.TrimSpace(target) {
	case seedanceroute_setting.PromoResidentZSeedance26Model,
		seedanceroute_setting.PromoResidentWan3PxModel,
		seedanceroute_setting.Wan3HkModel:
		// 有赞契约目标：完全复用常驻改派的闸门、改写与源模型计费口径。
		return reroutePromoToResidentTarget(c, body, sourceModel, billingOriginModel, target, true)

	case seedanceroute_setting.Promo25ManualTargetDoubao25,
		seedanceroute_setting.Seedance20FastDoubaoModel,
		seedanceroute_setting.DefaultPromoShortFullModel:
		return tryPromo25ManualDoubaoRoute(c, body, billingOriginModel, target)
	}
	return false
}

// tryPromo25ManualDoubaoRoute 把特惠请求按手动选择改派到漫屋（ch20）的豆包目标。
//
// 交付分辨率统一钉 720P：特惠对客恒定交付 720P（480P 请求源链路也会升档到 720P），
// 改派过去同样不能让老板/客户拿到比承诺低的画幅。
func tryPromo25ManualDoubaoRoute(
	c *gin.Context,
	body map[string]interface{},
	billingOriginModel string,
	target string,
) bool {
	sourceModel := seedanceroute_setting.Promo25ManualSourceModel
	if seedanceroute_setting.IsDoubaoLinkOff() {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：豆包链路已关闭（人工关闭或接单额度已满），转由后续规则处理",
			sourceModel, target))
		return false
	}
	if sourceResolutionTier(body) == "1080P" {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：请求指定 1080P（特惠只交付 720P，保持源链路 fail-loud）",
			sourceModel, target))
		return false
	}
	if !explicitSecondsIntegral(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由跳过 %s → %s：时长不是整数，保持源链路 fail-loud", sourceModel, target))
		return false
	}

	seconds, hasSeconds := extractRequestSeconds(body)
	if !hasSeconds || seconds <= 0 {
		seconds = promoResidentDefaultSeconds
	}

	var newBody map[string]interface{}
	var ok bool
	switch target {
	case seedanceroute_setting.Promo25ManualTargetDoubao25:
		// 豆包 2.5 Flash 契约：4–30 秒、固定 720p、只收参考图（不收参考音视频与首尾帧）。
		if seconds < 4 || seconds > 30 {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由跳过 %s → %s：时长 %d 秒超出目标 4–30 秒窗口", sourceModel, target, seconds))
			return false
		}
		if hasFrameMedia(body) {
			logger.LogInfo(c, fmt.Sprintf("手动路由跳过 %s → %s：请求带首尾帧，目标只收参考图", sourceModel, target))
			return false
		}
		newBody, ok = prepareSecondsRoute(c, body, seedanceroute_setting.Get(), target, seconds)
	case seedanceroute_setting.Seedance20FastDoubaoModel:
		// 目标自带 4–15 秒 / 480p~720p / 参考图 ≤9 张闸门。
		newBody, ok = prepareShortFastRoute(c, body, target, seconds)
	case seedanceroute_setting.DefaultPromoShortFullModel:
		// 与满血档（tryPromoShortFullRoute）同口径：4–15 秒、固定 720p、无首尾帧/参考音视频。
		if seconds < seedanceroute_setting.PromoShortFullMinSeconds ||
			seconds > seedanceroute_setting.PromoShortFullMaxSeconds {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由跳过 %s → %s：时长 %d 秒超出 4–15 秒窗口", sourceModel, target, seconds))
			return false
		}
		if hasFrameMedia(body) || requestHasReferenceAudioVideo(body) || hasUnsupportedMedia(body) {
			logger.LogInfo(c, fmt.Sprintf("手动路由跳过 %s → %s：请求带首尾帧或参考音视频", sourceModel, target))
			return false
		}
		if tier := sourceResolutionTier(body); tier == "480P" || tier == "1080P" {
			logger.LogInfo(c, fmt.Sprintf(
				"手动路由跳过 %s → %s：目标固定 720p，请求显式指定了 %s", sourceModel, target, tier))
			return false
		}
		newBody, ok = rewriteBodyForDoubaoWithDuration(
			c, body, seedanceroute_setting.Policy{}, target, seconds)
	}
	if !ok || newBody == nil {
		return false
	}
	// 统一钉 720P 交付（覆盖客户 480P 字面输入），计费倍率同步按源模型 720P 档。
	newBody["resolution"] = promoResidentDeliveryResolution
	if !applyRewrittenBody(c, newBody, billingOriginModel) {
		return false
	}
	setRouteBillingContext(c, seconds, sourceModelSizeRatio(sourceModel, promoResidentDeliveryResolution))
	logger.LogInfo(c, fmt.Sprintf(
		"手动路由：2.5 特惠手动优先，改派 %s → %s（%d 秒，交付 720P，来源 %s，计费仍按源模型）",
		sourceModel, target, seconds, promo25RouteTargetSource(body)))
	return true
}

// promo25RouteTargetSource 标注本次手动目标来自「请求参数」还是「后台开关」（仅日志用）。
func promo25RouteTargetSource(body map[string]interface{}) string {
	if strings.TrimSpace(requestedTiktokFastRerouteTarget(body)) != "" {
		return "请求参数"
	}
	return "后台开关"
}
