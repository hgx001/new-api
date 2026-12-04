package middleware

// MegaAI T3/T5 → seedance-2-5 的手动改派（2026-12-04 用户需求）。
//
//	客户请求  T3-seedance-2.5 / T5-seedance-2.5   渠道 33 MegaAI
//	内部改名为 seedance-2-5                       渠道 20 漫屋 ArcReel
//
// 与 wan3_guanwang_xindalu_route.go 同构（Content-Type 检查、/remix 跳过、
// readJSONRequestBody / applyRewrittenBody、RouteOriginModel 防二次改派、
// channelAvailabilityProbe 目标无渠道则不路由），差异只有两条：
//
//   - 计费按**客户请求的源模型**算。T3/T5 在 ModelPrice 里是 quota_type=1
//     的按次商品，而目标 seedance-2-5 的 adaptor（漫屋）对 2.5 这一档
//     EstimateBilling 返回 nil，不会塞任何倍率进来 —— 所以这里**不需要**
//     像 xindalu 那样覆盖 ContextKeyRouteBillingSizeRatio，只需写
//     routeOriginModel（applyRewrittenBody 负责），计费口径才不会漂到目标模型。
//     反过来补 ContextKeyRouteBillingSeconds 才是错的：那会把一口价乘成
//     「单价 × 秒数」。
//   - 请求体按**目标链路（漫屋 / 豆包官网）的契约重写**，不能只换 model：
//     漫屋只认顶层 input_reference / ratio / resolution / seconds 白名单，
//     源链路把参考图放在 metadata.media 里，整块透传会被静默丢图
//     （2026-11-25 任务 4047 同型事故）。所以复用规则一/九的
//     rewriteBodyForDoubaoWithDuration：抬参考图、抬分辨率、adaptive→auto、
//     秒数落在顶层，并整块剥掉 metadata。
//     时长/比例/素材**数值不改**，只换承载字段；转换失败就放弃改派。
//
// 跳过条件（照 xindalu 范式，全部放行原请求、不改写）：
//
//	非 application/json、/remix 路径、已被前置规则改派（计费原点已被写）、
//	请求没带秒数（目标链路按秒下发，源链路必填，缺了无法安全改派）、
//	带首尾帧（目标会把 first_frame/last_frame 当参考图，等于静默错交付）、
//	带参考视频 / 参考音频（目标链路只有纯文本 / 参考图）、
//	素材无法安全转换（data URI 参考图等）、目标模型在当前分组没有可用渠道。

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// t3t5TargetMaxReferenceImages 是目标链路（漫屋 seedance-2-5 / kindDoubaoVideo）
// 的参考图上限，与 relay/channel/task/manwu/adaptor.go 的 maxReferenceImages 一致。
//
// 为什么必须在这里挡：T3/T5 源链路允许 30 张（megabyai 能力表），目标只收 10 张；
// 11–30 张的请求在 MegaAI 本来能成功，改派后必被上游 invalid_input_reference 400，
// 属于「路由把能跑的请求改坏」。不确定就放行原链路是本文件的原则。
const t3t5TargetMaxReferenceImages = 10

// normalizeMediaTypeAliases 把 MegaAI 源契约的 media.type 别名归一成规范名。
//
// 源链路（relay/channel/task/megabyai）接受 image/video/audio 别名
// （wan30.go 的 switch），而本链路的判定（hasUnsupportedMedia / hasFrameMedia）
// 与改写（collectReferenceImages）只认 reference_image / reference_video /
// reference_audio。不归一：type:"image" 会被当成没有参考图 → 按纯文生视频扣费，
// type:"video"/"audio" 连挡板都不触发 → 素材静默丢失。
//
// 只改内存里的 map；后续若放弃改派，请求体不会被写回，原请求逐字节不变。
func normalizeMediaTypeAliases(body map[string]interface{}) {
	aliases := map[string]string{
		"image": "reference_image",
		"video": "reference_video",
		"audio": "reference_audio",
	}
	normalizeEntries := func(value interface{}) {
		items, ok := value.([]interface{})
		if !ok {
			return
		}
		for _, item := range items {
			entry, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			mediaType, ok := entry["type"].(string)
			if !ok {
				continue
			}
			if canonical, hit := aliases[strings.TrimSpace(mediaType)]; hit {
				entry["type"] = canonical
			}
		}
	}

	normalizeEntries(body["media"])
	metadata, _ := body["metadata"].(map[string]interface{})
	if metadata == nil {
		return
	}
	normalizeEntries(metadata["media"])
	if input, ok := metadata["input"].(map[string]interface{}); ok {
		normalizeEntries(input["media"])
	}
}

// T3T5Seedance25Route 把 T3/T5-seedance-2.5 的请求改派到 seedance-2-5。
//
// 必须挂在 Distribute() 之前、CaptureTaskRequestParams() 之后：
//   - Distribute 按 body 的 model 字段选渠道，改名必须发生在它之前；
//   - CaptureTaskRequestParams 要捕获**客户原始**请求参数，改名之后捕获就丢了。
func T3T5Seedance25Route() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !seedanceroute_setting.IsT3T5Seedance25Enabled() {
			c.Next()
			return
		}
		// 豆包链路被人工关闭或接单额度已满时不再送单：规则一同样受这个闸门约束
		// （setting.IsAnyRouteEnabled / secondsRuleActiveFor 都看 doubaoLinkOff），
		// 绕过它会把流量继续压进已宣布关闭的链路，还会被计入接单额度。
		if seedanceroute_setting.IsDoubaoLinkOff() {
			logger.LogInfo(c, "条件路由跳过 T3/T5→seedance-2-5 改派：豆包链路已关闭（人工关闭或接单额度已满）")
			c.Next()
			return
		}
		if !strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
			c.Next()
			return
		}
		// /remix 的模型由原任务决定，改名会破坏 remix 语义。
		if strings.HasSuffix(c.Request.URL.Path, "/remix") {
			c.Next()
			return
		}

		body, ok := readJSONRequestBody(c)
		if !ok {
			c.Next()
			return
		}
		modelName, _ := body["model"].(string)
		sourceModel := strings.TrimSpace(modelName)
		if !seedanceroute_setting.IsT3T5SourceModel(sourceModel) {
			c.Next()
			return
		}

		// 先归一 media.type 别名，后面的首尾帧/音视频判定和参考图搬迁才认得出
		// MegaAI 的 image/video/audio 写法（不归一 = 静默丢素材后照常扣费）。
		normalizeMediaTypeAliases(body)

		// 已被前置规则改派过的请求不二次改派：计费原点只能有一个。
		if origin := RouteOriginModel(c); origin != "" {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 T3/T5→seedance-2-5 改派：请求已由前置规则改派（计费原点 %s），不二次改派", origin))
			c.Next()
			return
		}

		// 秒数必填：T3/T5 与目标都按客户请求的秒数生成，缺了就无从改写。
		seconds, hasSeconds := extractRequestSeconds(body)
		if !hasSeconds {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 T3/T5→seedance-2-5 改派：请求未带秒数（无法安全下发），保持 %s 原链路", sourceModel))
			c.Next()
			return
		}
		if _, ok := doubaoSecondsFor(seconds); !ok {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 T3/T5→seedance-2-5 改派：%d 秒非法，保持 %s 原链路", seconds, sourceModel))
			c.Next()
			return
		}

		// 首尾帧不路由：目标链路会把 first_frame/last_frame 当参考图收下，
		// 语义从「首尾帧」变成「参考图」，属于静默错交付。
		if hasFrameMedia(body) {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 T3/T5→seedance-2-5 改派：请求带首尾帧，保持 %s 原链路", sourceModel))
			c.Next()
			return
		}

		// 顶层 videos/video 也要单独查：hasUnsupportedMedia 只覆盖 audio 与 media 数组。
		var mediaReq relaycommon.TaskSubmitReq
		if raw, err := common.Marshal(body); err == nil && common.Unmarshal(raw, &mediaReq) == nil {
			if hasReferenceVideoRequest(mediaReq) {
				logger.LogInfo(c, fmt.Sprintf(
					"条件路由跳过 T3/T5→seedance-2-5 改派：请求带参考视频（目标链路不接音视频），保持 %s 原链路", sourceModel))
				c.Next()
				return
			}
		}

		targetModel := seedanceroute_setting.T3T5TargetModel

		// doubaoTargetUsable：参考音视频挡板 + 目标模型在当前分组是否有渠道。
		// 没有可用渠道时必须放行原请求 —— 改写后 Distribute 只会用目标模型重选，
		// 不会退回 MegaAI，客户会直接撞 503。
		if !doubaoTargetUsable(c, body, targetModel) {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 T3/T5→seedance-2-5 改派：目标 %s 不可用（无渠道或带参考音视频）", targetModel))
			c.Next()
			return
		}

		// 参考图数量挡板：T3/T5 源链路允许 30 张，目标只收 10 张。
		// 超限时改派必被上游 400，而原链路本来能成功 —— 放行原请求。
		// allowDataURL=true 只用于计数：data URI 的拒绝交给改写函数统一处理。
		images, hasUnsupported := collectReferenceImages(body, true)
		if !hasUnsupported && len(images) > t3t5TargetMaxReferenceImages {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 T3/T5→seedance-2-5 改派：参考图 %d 张超过目标上限 %d 张，保持 %s 原链路",
				len(images), t3t5TargetMaxReferenceImages, sourceModel))
			c.Next()
			return
		}

		rewritten, ok := rewriteBodyForDoubaoWithDuration(c, body, seedanceroute_setting.Policy{}, targetModel, seconds)
		if !ok {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 T3/T5→seedance-2-5 改派：请求体无法安全转成目标契约，保持 %s 原链路", sourceModel))
			c.Next()
			return
		}
		if !applyRewrittenBody(c, rewritten, sourceModel) {
			c.Next()
			return
		}

		// 计费仍按源模型：routeOriginModel 已由 applyRewrittenBody 写入，
		// 报价/日志/结算三处统一走 RelayInfo.BillingModelName。
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由：%s 改派到 %s（漫屋 ch20；仍按 %s 按次计费，%d 秒）",
			sourceModel, targetModel, sourceModel, seconds))
		c.Next()
	}
}
