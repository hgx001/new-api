package middleware

// seedance-2-5 的手动改派（2026-12-04 用户需求）。
//
// 一个中间件服务两个独立的开关，两者**只有目标模型相同**：
//
//	开关 A  T3-seedance-2.5 / T5-seedance-2.5   渠道 33 MegaAI      → seedance-2-5（漫屋 ch20）
//	开关 B  seedance-2.5-kivo                   渠道 17 有赞 Wan3   → seedance-2-5（漫屋 ch20）
//
// 判定：源模型落在哪个开关的源模型集合里，就看**那个**开关；其它模型直接放行。
// 两个开关互不影响 —— 只开 A 时 kivo 留在有赞，只开 B 时 T3/T5 留在 MegaAI。
//
// 与 wan3_guanwang_xindalu_route.go 同构（Content-Type 检查、/remix 跳过、
// readJSONRequestBody / applyRewrittenBody、RouteOriginModel 防二次改派、
// channelAvailabilityProbe 目标无渠道则不路由），差异只有两条：
//
//   - 计费按**客户请求的源模型**算。T3/T5 与 kivo 在 ModelPrice 里都是
//     quota_type=1 的按次商品，而目标 seedance-2-5 的 adaptor（漫屋）对 2.5
//     这一档 EstimateBilling 返回 nil，不会塞任何倍率进来 —— 所以这里
//     **不需要**像 xindalu 那样覆盖 ContextKeyRouteBillingSizeRatio，只需写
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
//	两个开关都关、源模型不属于任何开关的集合、非 application/json、
//	/remix 路径、已被前置规则改派（计费原点已被写）、豆包链路闸门关闭、
//	请求没带秒数（目标链路按秒下发，源链路必填，缺了无法安全改派）、
//	带首尾帧（目标会把 first_frame/last_frame 当参考图，等于静默错交付）、
//	带参考视频 / 参考音频（目标链路只有纯文本 / 参考图）、
//	素材无法安全转换（data URI 参考图等）、目标模型在当前分组没有可用渠道。

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/youzanwan3"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// seedance25TargetMaxReferenceImages 是目标链路（漫屋 seedance-2-5 / kindDoubaoVideo）
// 的参考图上限，与 relay/channel/task/manwu/adaptor.go 的 maxReferenceImages 一致。
//
// 为什么必须在这里挡：两个源链路都允许超过 10 张（MegaAI 能力表 30 张，
// 有赞契约同样更宽），目标只收 10 张；超限请求在源链路本来能成功，改派后必被
// 上游 invalid_input_reference 400，属于「路由把能跑的请求改坏」。
// 不确定就放行原链路是本文件的原则。
const seedance25TargetMaxReferenceImages = 10

// normalizeMediaTypeAliases 把源契约的 media.type 别名归一成规范名。
//
// 源链路（relay/channel/task/megabyai 的 wan30.go、有赞同族）接受
// image/video/audio 别名，而本链路的判定（hasUnsupportedMedia / hasFrameMedia）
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

// seedance25ManualSwitch 描述「某个源模型归哪个开关管」，给日志用。
type seedance25ManualSwitch struct {
	// label 是日志里的开关名（"T3/T5→seedance-2-5" / "kivo→seedance-2-5"）。
	//
	// 两个开关的目标模型相同、跳过原因高度重叠，日志不带开关名就没法判断
	// 是哪颗按钮在起作用。
	label string
	// enabled 是**该源模型对应开关**当前是否打开。
	enabled bool
}

// seedance25ManualSwitchFor 返回源模型对应的开关（不认识的模型返回 false）。
//
// 刻意用精确匹配而非前缀："seedance-2.5-" 前缀下有多个商品
// （kivo / 促销族 / trinity 档），一刀切会把没打算改派的商品一起换掉。
func seedance25ManualSwitchFor(sourceModel string) (seedance25ManualSwitch, bool) {
	switch {
	case seedanceroute_setting.IsT3T5SourceModel(sourceModel):
		return seedance25ManualSwitch{
			label:   "T3/T5→seedance-2-5",
			enabled: seedanceroute_setting.IsT3T5Seedance25Enabled(),
		}, true
	case seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel):
		return seedance25ManualSwitch{
			label:   "seedance-2.5-kivo→seedance-2-5",
			enabled: seedanceroute_setting.IsKivoSeedance25Enabled(),
		}, true
	default:
		return seedance25ManualSwitch{}, false
	}
}

// Seedance25ManualRoute 把 T3/T5 与 kivo 的请求（各自开关打开时）改派到 seedance-2-5。
//
// 必须挂在 Distribute() 之前、CaptureTaskRequestParams() 之后：
//   - Distribute 按 body 的 model 字段选渠道，改名必须发生在它之前；
//   - CaptureTaskRequestParams 要捕获**客户原始**请求参数，改名之后捕获就丢了。
func Seedance25ManualRoute() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 两个开关都关时连请求体都不读：线上绝大多数流量走这里。
		if !seedanceroute_setting.IsT3T5Seedance25Enabled() &&
			!seedanceroute_setting.IsKivoSeedance25Enabled() {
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
		manual, hit := seedance25ManualSwitchFor(sourceModel)
		if !hit || !manual.enabled {
			// 不归这两个开关管，或归它管但开关关着 —— 都完全不介入。
			c.Next()
			return
		}

		// 先归一 media.type 别名，后面的首尾帧/音视频判定和参考图搬迁才认得出
		// 源链路的 image/video/audio 写法（不归一 = 静默丢素材后照常扣费）。
		normalizeMediaTypeAliases(body)

		// 已被前置规则改派过的请求不二次改派：计费原点只能有一个。
		if origin := RouteOriginModel(c); origin != "" {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：请求已由前置规则改派（计费原点 %s），不二次改派", manual.label, origin))
			c.Next()
			return
		}

		// 豆包链路被人工关闭或接单额度已满时不再送单：规则一同样受这个闸门约束
		// （setting.IsAnyRouteEnabled / secondsRuleActiveFor 都看 doubaoLinkOff），
		// 绕过它会把流量继续压进已宣布关闭的链路，还会被计入接单额度。
		if seedanceroute_setting.IsDoubaoLinkOff() {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：豆包链路已关闭（人工关闭或接单额度已满）", manual.label))
			c.Next()
			return
		}

		// 秒数必填：源与目标都按客户请求的秒数生成，缺了就无从改写。
		seconds, hasSeconds := extractRequestSeconds(body)
		if !hasSeconds {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：请求未带秒数（无法安全下发），保持 %s 原链路", manual.label, sourceModel))
			c.Next()
			return
		}
		if _, ok := doubaoSecondsFor(seconds); !ok {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：%d 秒非法，保持 %s 原链路", manual.label, seconds, sourceModel))
			c.Next()
			return
		}

		// ── kivo 专属闸门：时长窗口 + 每日配额（2026-12-04 用户需求）──
		//
		// 用户原话：「限制一天只能路由 10 条到豆包，超过就走原路线，可以手动
		// 设置要路由多少条；再加一个时长配置，比如选择大于 20 秒的这样。」
		//
		// 只管 kivo（T3/T5 那颗开关没有这两个约束）：它们是有赞 Wan3 上的
		// 按秒商品，运营按「条数/时长」调节的是往豆包送单的节奏；
		// T3/T5 是 MegaAI 的一口价按次商品，配额口径不同，硬套会互相偷额度。
		if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
			if !seedanceroute_setting.KivoSeedance25SecondsAllowed(seconds) {
				logger.LogInfo(c, fmt.Sprintf(
					"条件路由跳过 %s 改派：%d 秒不在改派窗口（%s），保持 %s 原链路",
					manual.label, seconds,
					kivoSecondsWindowLabel(), sourceModel))
				c.Next()
				return
			}
			if seedanceroute_setting.KivoSeedance25QuotaExhausted(time.Now().Unix()) {
				logger.LogInfo(c, fmt.Sprintf(
					"条件路由跳过 %s 改派：今日配额已满（%d/%d 条），保持 %s 原链路",
					manual.label,
					seedanceroute_setting.KivoSeedance25RoutedToday(time.Now().Unix()),
					seedanceroute_setting.KivoSeedance25MaxPerDay(), sourceModel))
				c.Next()
				return
			}
		}

		// 首尾帧不路由：目标链路会把 first_frame/last_frame 当参考图收下，
		// 语义从「首尾帧」变成「参考图」，属于静默错交付。
		if hasFrameMedia(body) {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：请求带首尾帧，保持 %s 原链路", manual.label, sourceModel))
			c.Next()
			return
		}

		// 顶层 videos/video 也要单独查：hasUnsupportedMedia 只覆盖 audio 与 media 数组。
		var mediaReq relaycommon.TaskSubmitReq
		if raw, err := common.Marshal(body); err == nil && common.Unmarshal(raw, &mediaReq) == nil {
			if hasReferenceVideoRequest(mediaReq) {
				logger.LogInfo(c, fmt.Sprintf(
					"条件路由跳过 %s 改派：请求带参考视频（目标链路不接音视频），保持 %s 原链路",
					manual.label, sourceModel))
				c.Next()
				return
			}
		}

		// 两个开关的目标是同一条货源，常量在设置包里已共用（KivoSeedance25TargetModel）。
		targetModel := seedanceroute_setting.T3T5TargetModel

		// doubaoTargetUsable：参考音视频挡板 + 目标模型在当前分组是否有渠道。
		// 没有可用渠道时必须放行原请求 —— 改写后 Distribute 只会用目标模型重选，
		// 不会退回源渠道，客户会直接撞 503。
		if !doubaoTargetUsable(c, body, targetModel) {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：目标 %s 不可用（无渠道或带参考音视频），保持 %s 原链路",
				manual.label, targetModel, sourceModel))
			c.Next()
			return
		}

		// 参考图数量挡板：源链路比目标宽，超限时改派必被上游 400，
		// 而原链路本来能成功 —— 放行原请求。
		// allowDataURL=true 只用于计数：data URI 的拒绝交给改写函数统一处理。
		images, hasUnsupported := collectReferenceImages(body, true)
		if !hasUnsupported && len(images) > seedance25TargetMaxReferenceImages {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：参考图 %d 张超过目标上限 %d 张，保持 %s 原链路",
				manual.label, len(images), seedance25TargetMaxReferenceImages, sourceModel))
			c.Next()
			return
		}

		// 客户**原始**分辨率口径：改派会把分辨率升级成 720p（豆包不按分辨率
		// 差价），但计费必须按客户买的那一档算 —— 所以先把原始档位记下来。
		originalTier := sourceResolutionTier(body)

		rewritten, ok := rewriteBodyForDoubaoWithDuration(c, body, seedanceroute_setting.Policy{}, targetModel, seconds)
		if !ok {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：请求体无法安全转成目标契约，保持 %s 原链路", manual.label, sourceModel))
			c.Next()
			return
		}
		// 分辨率统一给 720p（用户 2026-12-04 口径「改派到豆包的都默认 720p，
		// 给他升级」）：豆包不按分辨率区分价格，480P 的请求送 720p 成本不变，
		// 对客户是免费升级。1080P 请求**不降档**（2.5 支持 1080P，降成 720p
		// 是客户看得见的画质损失），保持原档。
		if originalTier != "1080P" {
			rewritten["resolution"] = "720p"
		}

		if !applyRewrittenBody(c, rewritten, sourceModel) {
			c.Next()
			return
		}

		// 改派已经成立（body 已改写、请求即将分发）→ 推进 kivo 当日配额。
		//
		// 计数点选「改派成立」而不是「任务受理成功」：这条配额管的是
		// 「今天一共把多少条 kivo 送去了豆包」，每次送单都是一次真实的
		// 额度押注；上游拒绝的单同样占用了运营给的批次。
		// （豆包链路那条 ObserveDoubaoLinkAccepted 计的是**受理成功**，
		// 因为它的额度是上游按成功单结算的 —— 两者口径不同是刻意的。）
		if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
			observeKivoSeedance25Routed(c)
		}

		// ── 第二跳：seedance-2-5 → 豆包标准版 seedance-2-0（≤15 秒）──
		//
		// 为什么必须在本函数里补判一次（2026-12-04 实测）：
		//
		//	短时分流住在 Seedance25TeHuiRoute 里，而它在链路里排在**本函数之前**。
		//	那时 body 的 model 还是源模型（seedance-2.5-kivo / T3 / T5），
		//	那些规则只认促销族的源模型 / 精确的 seedance-2-5，直接跳过；
		//	等本函数把 model 改成 seedance-2-5，它们早已跑完，不会再判第二次。
		//	结果：≤15 秒的 kivo/T3/T5 请求停在 2.5 上，没拿到短档。
		//
		// 目标取**标准版 seedance-2-0**（不是 seedance-2-0-fast）：
		// 用户 2026-12-04 口径「≤15 秒走 2.0，不要走 fast」——
		// 与促销族满血档同一条链路、同一个开关（promo_short_full），
		// 运营只勾一个按钮就能同时控制促销族与手动改派两边的短时长去向。
		//
		// 计费原点仍传 sourceModel：客户买的是源商品的按次价，多跳一次不能
		// 变成目标链路的按秒价（标准版 adaptor 会按秒计价，必须屏蔽倍率）。
		shortFull := tryShortFullAfterManualRoute(c, rewritten, sourceModel)

		// ── 计费锚定在**源模型**的口径（2026-12-04 修资金 bug）──
		//
		// 目标链路（漫屋）的 adaptor 只按它自己的模型报倍率：
		//   - seedance-2-5 → EstimateBilling 返回 nil（按次），
		//   - seedance-2-0 → 只给 seconds（按秒），不含分辨率档倍率。
		// 而单价取的是**源模型**的 ModelPrice：
		//   - kivo 是按秒 × 分辨率档（480P/720P/1080P = 1.0 / 1.6 / 4.2）；
		//   - T3/T5 是按次一口价。
		// 不在这里补齐，kivo 改派的单子只会扣一个「秒」都不到的固定价：
		// 2026-12-04 台账实测 15/23/30 秒一律 ¥0.25
		// （应收 ¥3.75 / ¥5.75 / ¥7.50，少收 15~30 倍）。
		// ⚠️ 判据不能用 constant.IsTaskPerCallModel：它只覆盖能力组里的按次档
		// 与 TaskPerCallModels 名单，T3/T5 两个 MegaAI 一口价商品**不在**名单里
		// （它们的按次是靠 megabyai adaptor 自己 EstimateBilling 返回 nil 实现的）。
		// 用错的后果：T3/T5 被当成按秒 → 补上秒数 → ¥4.8 变成 ¥4.8×秒数。
		// 这里按**源商品自身**的计价口径显式分支：kivo 按秒，其余（T3/T5）按次。
		if !isManualRoutePerSecondSource(sourceModel) {
			// 按次商品：一口价，屏蔽目标链路的按秒倍率。
			common.SetContextKey(c, constant.ContextKeyRouteSuppressTaskRatios, true)
		} else {
			// 按秒商品：秒数取客户请求（kivo/二春等源商品的参考视频不并入售价），
			// 分辨率倍率按**客户原始档位**（升级交付不涨价）。
			rawResolution, rawSize, rawMetadataResolution := sourceResolutionInputs(body)
			setRouteBillingContext(c, seconds,
				youzanwan3.RouteBillingSizeRatioForRequest(
					sourceModel, rawResolution, rawSize, rawMetadataResolution))
		}

		// 计费仍按源模型：routeOriginModel 已由 applyRewrittenBody 写入，
		// 报价/日志/结算三处统一走 RelayInfo.BillingModelName。
		finalModel, _ := rewritten["model"].(string)
		if shortFull {
			finalModel = seedanceroute_setting.DefaultPromoShortFullModel
		}
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由：%s 改派到 %s（漫屋 ch20；仍按 %s %s，%d 秒）",
			sourceModel, finalModel, sourceModel,
			billingModeLabel(sourceModel), seconds))
		c.Next()
	}
}

// sourceResolutionInputs 取客户**原始**请求里的分辨率表达（改派前调用）。
//
// 三个入口都要取出来交给 youzanwan3 的解析器按它自己的顺序判断：
// 顶层 resolution → metadata.resolution → 顶层 size —— 少取一个，
// 「客户只在 size 里写了 1080P」这类请求就会按缺省档计费（少收）。
func sourceResolutionInputs(body map[string]interface{}) (resolution, size, metadataResolution string) {
	resolution, _ = body["resolution"].(string)
	size, _ = body["size"].(string)
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		metadataResolution, _ = metadata["resolution"].(string)
	}
	return strings.TrimSpace(resolution), strings.TrimSpace(size), strings.TrimSpace(metadataResolution)
}

// billingModeLabel 给日志用：这条源商品是按次还是按秒计费。
func billingModeLabel(model string) string {
	if isManualRoutePerSecondSource(model) {
		return "按秒"
	}
	return "按次"
}

// isManualRoutePerSecondSource 判断本开关的某个源商品是不是**按秒**计价。
//
// 目前唯一按秒的是 seedance-2.5-kivo（¥0.25/秒起，三档分辨率倍率 1.0/1.6/4.2）；
// T3-seedance-2.5 与 T5-seedance-2.5 都是 MegaAI 的一口价按次商品。
//
// 为什么不问 adaptor / constant：源商品分布在两个渠道包（有赞 youzanwan3 与
// MegaAI megabyai），各自的 EstimateBilling 口径不对外暴露；而
// constant.IsTaskPerCallModel 又只认名单内的模型（T3/T5 不在名单里）——
// 用它会把 T3/T5 误判成按秒，补上秒数后 ¥4.8 变成 ¥4.8×秒数。
// 三个源商品是这一条规则的**全部**输入，显式分支比间接推断更安全。
func isManualRoutePerSecondSource(model string) bool {
	return seedanceroute_setting.IsKivoSeedance25SourceModel(model)
}

// kivoSecondsWindowLabel 把时长窗口渲染成日志/报错里的一句话。
func kivoSecondsWindowLabel() string {
	minSeconds := seedanceroute_setting.KivoSeedance25MinSeconds()
	maxSeconds := seedanceroute_setting.KivoSeedance25MaxSeconds()
	switch {
	case minSeconds > 0 && maxSeconds > 0:
		return fmt.Sprintf("%d-%d 秒", minSeconds, maxSeconds)
	case minSeconds > 0:
		return fmt.Sprintf("≥%d 秒", minSeconds)
	case maxSeconds > 0:
		return fmt.Sprintf("≤%d 秒", maxSeconds)
	default:
		return "不限时长"
	}
}

// kivoQuotaMu 串行化「读计数 → +1 → 写库」。
//
// 必须串行：两个请求可能同时读到「已送 9」（上限 10），各写 10 ——
// 那就多送了一单，超出运营给的额度。宁可少送不可多发。
var kivoQuotaMu sync.Mutex

// updateKivoRoutePolicyOption 是 kivo 配额计数的落库钩子。
//
// 单独抽成变量只为一个目的：让用例能在没有数据库的情况下验证「计数 +1、
// 到上限后不再改派」—— 直接用 model.UpdateOption 时 DB 是 nil，
// 用例只能绕开计数路径，那段逻辑就永远测不到。
// 与 service.persistRoutePolicy 的 updateRoutePolicyOption 同一写法。
var updateKivoRoutePolicyOption = model.UpdateOption

// observeKivoSeedance25Routed 在一条 kivo 请求**确实被改派**之后推进当日计数。
//
// 没配上限（0 = 不限）时直接返回：不读策略、不加锁、不写库 ——
// 否则每条 kivo 请求都要写一次 options 表（一天几千次无意义的写）。
//
// 写库失败不让请求崩掉：任务已经走上目标链路，计数只是运营的额度台账，
// 下一条请求还会再试一次。
func observeKivoSeedance25Routed(c *gin.Context) {
	if seedanceroute_setting.KivoSeedance25MaxPerDay() <= 0 {
		return
	}

	kivoQuotaMu.Lock()
	defer kivoQuotaMu.Unlock()

	now := time.Now().Unix()
	// 加锁后重新克隆（With... 内部读**当前**全局值）：
	// 进临界区前那次读可能已经过期。
	policy := seedanceroute_setting.WithKivoSeedance25RoutedIncrement(now)
	raw, err := common.Marshal(policy)
	if err != nil {
		logger.LogWarn(c, "kivo 改派计数序列化失败："+err.Error())
		return
	}
	if err := updateKivoRoutePolicyOption(seedanceroute_setting.OptionKey, string(raw)); err != nil {
		logger.LogWarn(c, fmt.Sprintf(
			"kivo 改派计数写入失败（下一条请求会再试）：%d/%d err=%v",
			policy.Seedance25KivoRoutedCount, policy.Seedance25KivoMaxPerDay, err))
		return
	}

	logger.LogInfo(c, fmt.Sprintf(
		"kivo 改派计数：今日已送 %d/%d 条",
		policy.Seedance25KivoRoutedCount, policy.Seedance25KivoMaxPerDay))
}
