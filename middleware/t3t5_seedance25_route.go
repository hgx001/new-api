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
