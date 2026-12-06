package middleware

// seedance-2-5 的手动改派（2026-12-04 用户需求）。
//
// 一个中间件服务两个独立的开关，两者**只有目标模型相同**：
//
//	开关 A  T3-seedance-2.5-flash / T5-seedance-2.5  MegaAI        → seedance-2-5（漫屋 ch20）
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
//	**不在该源商品自己的时长窗口内**、**该源商品的当日配额已用满**、
//	带首尾帧（目标会把 first_frame/last_frame 当参考图，等于静默错交付）、
//	带参考视频 / 参考音频（目标链路只有纯文本 / 参考图）、
//	素材无法安全转换（data URI 参考图等）、目标模型在当前分组没有可用渠道。

import (
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel/task/megabyai"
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
	// flash 表示这条请求走的是 kivo 的**第二个目标**（T3-seedance-2.5-flash）。
	//
	// 两条路的契约完全不同：豆包那路只收参考图、要按目标契约重写整份 body；
	// flash 那路（MegaAI）收参考音视频、body 只需换 model 与分辨率。
	// 用一个布尔区分，比在两个函数里重复判模型名安全。
	flash bool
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
		// 两个目标互斥（写入口保证），这里仍按「先判 flash」写死顺序：
		// 万一配置被 SQL 手改成两个都开，落点必须是确定的 ——
		// flash 是更便宜的一侧（¥4.8/次 vs 豆包按秒），先判它。
		if seedanceroute_setting.IsKivoSeedance25FlashEnabled() {
			return seedance25ManualSwitch{
				label:   "seedance-2.5-kivo→T3-seedance-2.5-flash",
				enabled: true,
				flash:   true,
			}, true
		}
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
			!seedanceroute_setting.IsKivoSeedance25Enabled() &&
			!seedanceroute_setting.IsKivoSeedance25FlashEnabled() {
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
		// flash 那一路不走豆包，不受这个闸门约束：豆包额度用完时，
		// 运营恰恰希望 kivo 还能改派到 flash（否则只能回源链路）。
		if !manual.flash && seedanceroute_setting.IsDoubaoLinkOff() {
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

		// ── kivo → T3-seedance-2.5-flash（第二个目标，与豆包互斥）──
		//
		// 与豆包那一路的契约差异太大（收参考音视频、只出 720p、按次 ¥4.8），
		// 所以走独立函数：共用会逼着在每个判定里加 if，反而更容易漏。
		if manual.flash {
			tryKivoFlashRoute(c, body, sourceModel, seconds)
			c.Next()
			return
		}

		// ── 各源商品自己的闸门：时长窗口 + 每日配额 ──
		//
		// 用户 2026-12-04 给 kivo 提的需求、2026-12-06 扩到 T3-flash/T5：
		// 「限制一天只能路由 N 条到豆包，超过就走原路线；再加一个时长配置，
		// 比如选择大于 20 秒的这样。」
		//
		// 两组配置**各自独立**：kivo 是有赞的按秒商品，T3-flash/T5 是 MegaAI
		// 的按次商品，运营按「条数/时长」调节的是两条不同的成本曲线。
		// 共用一个计数器会让两边互相偷额度，运营永远对不上账。
		//
		// ⚠️ 这里只判「该不该送」，**不扣额度** —— 计数打在
		// controller/relay.go 的「任务落库成功之后」，因为「送了」的定义是
		// 上游真接下了：校验失败（空 prompt 400）、目标无渠道、被上游内容审核
		// 拒绝的单都不该扣运营的额度。
		if !manualRouteSecondsAllowed(sourceModel, seconds) {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：%d 秒不在改派窗口（%s），保持 %s 原链路",
				manual.label, seconds, manualRouteWindowLabel(sourceModel), sourceModel))
			c.Next()
			return
		}
		now := time.Now().Unix()
		if manualRouteQuotaExhausted(sourceModel, now) {
			routed, maxPerDay := manualRouteQuotaProgress(sourceModel, now)
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：今日配额已满（%d/%d 条），保持 %s 原链路",
				manual.label, routed, maxPerDay, sourceModel))
			c.Next()
			return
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

		// ── 原子占位（2026-12-06 审查发现超发后补）──
		//
		// 上面那次 manualRouteQuotaExhausted 只是「明显已满」的便宜早退；
		// 真正保证不超发的是这里的占位：读计数与占槽在 setting 层同一把锁里完成，
		// 并发 N 条时只有 max - routed 条能拿到槽位。
		//
		// 占位放在这里而不是更早：前面那些挡板（首尾帧 / 参考音视频 / 参考图超限 /
		// 目标无渠道）注定不改派的请求不该压着槽位，否则会把能送的单挡在门外。
		// 成功送出去的要占着槽位直到请求结束 —— 那时计数才 +1（受理之后），
		// 中间这段空窗正是超发的来源。
		if !manualRouteReserveSlot(sourceModel, now) {
			spent := manualRouteQuotaSpent(sourceModel, now)
			_, maxPerDay := manualRouteQuotaProgress(sourceModel, now)
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 %s 改派：今日配额已满（已送+在途 %d/%d 条），保持 %s 原链路",
				manual.label, spent, maxPerDay, sourceModel))
			c.Next()
			return
		}
		// 释放必须成对且只释放一次：改写失败要在**进入下游之前**释放（那条请求
		// 走的是源链路，不该压着豆包槽位）；正常改派则等 c.Next() 跑完再释放。
		slotReleased := false
		releaseSlot := func() {
			if !slotReleased {
				slotReleased = true
				manualRouteReleaseSlot(sourceModel)
			}
		}
		defer releaseSlot()

		rewritten, ok := rewriteBodyForDoubaoWithDuration(c, body, seedanceroute_setting.Policy{}, targetModel, seconds)
		if !ok {
			releaseSlot()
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
			// 改写没落地 = 这条请求仍走源链路，槽位要立刻还回去。
			releaseSlot()
			c.Next()
			return
		}

		// 打标记：这条请求是改派去豆包的（分商品各一个标记）。
		//
		// 计数**不在这里做** —— 这里还不知道上游会不会受理（空 prompt、
		// 内容审核、目标渠道抖动都可能让这一条根本不产生豆包消耗）。
		// 计在 controller/relay.go 的「任务落库成功之后」，与豆包链路接单
		// 计数同一口径：只有真的受理了才扣运营给的额度。
		//
		// 两个商品各用各的标记：kivo 与 T3-flash/T5 的每日配额互相独立，
		// 共用一个标记会让一边的受理悄悄推进另一边的计数。
		if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
			common.SetContextKey(c, constant.ContextKeyKivoSeedance25Rerouted, true)
		} else if seedanceroute_setting.IsT3T5SourceModel(sourceModel) {
			common.SetContextKey(c, constant.ContextKeyT3T5Seedance25Rerouted, true)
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

// manualRouteWindowLabel 把某个源商品改派窗口渲染成日志里的一句话。
//
// 两个商品的窗口各自独立（kivo 一套、T3-flash/T5 一套），日志里必须写清
// 是哪一套 —— 只写「不在窗口内」运营无法判断该去改哪个输入框。
func manualRouteWindowLabel(sourceModel string) string {
	if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
		return secondsWindowLabel(
			seedanceroute_setting.KivoSeedance25MinSeconds(),
			seedanceroute_setting.KivoSeedance25MaxSeconds())
	}
	return secondsWindowLabel(
		seedanceroute_setting.T3T5Seedance25MinSeconds(),
		seedanceroute_setting.T3T5Seedance25MaxSeconds())
}

// manualRouteSecondsAllowed 判断该源商品的请求时长是否落在它自己的窗口内。
func manualRouteSecondsAllowed(sourceModel string, seconds int) bool {
	if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
		return seedanceroute_setting.KivoSeedance25SecondsAllowed(seconds)
	}
	return seedanceroute_setting.T3T5Seedance25SecondsAllowed(seconds)
}

// manualRouteQuotaExhausted 判断该源商品本周期的每日条数是否已用满。
//
// 未配上限（0 = 不限）时永远返回 false —— 默认状态下这一步是零开销的。
func manualRouteQuotaExhausted(sourceModel string, now int64) bool {
	if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
		return seedanceroute_setting.KivoSeedance25QuotaExhausted(now)
	}
	return seedanceroute_setting.T3T5Seedance25QuotaExhausted(now)
}

// manualRouteQuotaProgress 返回「本周期已送 / 上限」，只给日志用。
func manualRouteQuotaProgress(sourceModel string, now int64) (routed, maxPerDay int) {
	if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
		return seedanceroute_setting.KivoSeedance25RoutedToday(now),
			seedanceroute_setting.KivoSeedance25MaxPerDay()
	}
	return seedanceroute_setting.T3T5Seedance25RoutedToday(now),
		seedanceroute_setting.T3T5Seedance25MaxPerDay()
}

// manualRouteReserveSlot 是「判定 + 占位」的原子版本（2026-12-06 审查发现超发后补）。
//
// 为什么需要它：上面的 manualRouteQuotaExhausted 只**读**计数，真正 +1 发生在
// 任务落库之后（service.Observe*）。两条读之间没有任何互斥 —— 同一瞬间进来的
// N 条请求会一起读到「还没满」而全部送出去，15 条/天的闸门在批量提交下失效。
// 这里在读计数后立刻占一个在途槽（进程内、不落库），把「判定→送单」这段窗口
// 收成原子的：闸门的实际口径 = routed + inflight >= max。
//
// 占位要在所有其它闸门都过了之后再占（见调用点）：早占会让「带参考视频」
// 这类注定不改派的请求也压着槽位，把能送的单挡在门外。
//
// 返回 false 表示本周期已满，调用方应放行原请求（留在源链路）。
func manualRouteReserveSlot(sourceModel string, now int64) bool {
	if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
		return seedanceroute_setting.ReserveKivoSeedance25Slot(now)
	}
	return seedanceroute_setting.ReserveT3T5Seedance25Slot(now)
}

// manualRouteReleaseSlot 释放 manualRouteReserveSlot 占的槽位（必须成对调用）。
func manualRouteReleaseSlot(sourceModel string) {
	if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
		seedanceroute_setting.ReleaseKivoSeedance25Slot()
		return
	}
	seedanceroute_setting.ReleaseT3T5Seedance25Slot()
}

// manualRouteQuotaSpent 返回「已送 + 在途」，只给日志用。
func manualRouteQuotaSpent(sourceModel string, now int64) (spent int) {
	routed, _ := manualRouteQuotaProgress(sourceModel, now)
	if seedanceroute_setting.IsKivoSeedance25SourceModel(sourceModel) {
		return routed + seedanceroute_setting.KivoSeedance25Inflight()
	}
	return routed + seedanceroute_setting.T3T5Seedance25Inflight()
}

// secondsWindowLabel 是两条改派路共用的窗口文案（闭区间语义）。
func secondsWindowLabel(minSeconds, maxSeconds int) string {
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

// tryKivoFlashRoute 把 kivo 的请求改派到 T3-seedance-2.5-flash（MegaAI）。
//
// 返回 true = 已改写并接管这条请求；false = 放弃改派（调用方放行原请求）。
//
// 与豆包那一路的契约差异（决定了这里的判定完全不同）：
//
//	目标   T3-seedance-2.5-flash：只出 720p、4–30 秒、收参考图/视频/音频，
//	      素材上限 10 图 / 5 视频 / 5 音频，按次 ¥4.8。
//	豆包   seedance-2-5：480P/720P/1080P、只收参考图、不带音视频。
//
// 因此：
//   - **收**参考视频/音频（豆包那路要挡，这里不能跟着挡）；
//   - 素材条数要按 flash 自己的能力表挡（客户传 20 张图时 kivo 原链路能跑，
//     改派过去必被上游拒单 —— 那等于我们把能跑的请求改坏了）；
//   - 客户明确要 1080P 时**不改派**（flash 只有 720p，降档是客户看得见的损失）；
//   - 不做第二跳（flash 本身就是这侧的短档，再跳没有更便宜的落点）。
func tryKivoFlashRoute(c *gin.Context, body map[string]interface{}, sourceModel string, seconds int) bool {
	targetModel := seedanceroute_setting.KivoSeedance25FlashTargetModel

	if !seedanceroute_setting.KivoSeedance25FlashSecondsAllowed(seconds) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：%d 秒不在改派窗口（%s），保持 %s 原链路",
			"kivo→flash", seconds, kivoFlashSecondsWindowLabel(), sourceModel))
		return false
	}

	// 显式 1080P 留在原链路：flash 只有 720p。静默降档比不改派更糟 ——
	// 客户按 1080P 付了钱（kivo 1080P 档 ¥1.05/秒），拿到的是 720p。
	originalTier := sourceResolutionTier(body)
	if originalTier == "1080P" {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：客户要求 1080P（目标只出 720p），保持 %s 原链路",
			"kivo→flash", sourceModel))
		return false
	}

	// 首尾帧：MegaAI 会把 first_frame/last_frame 当参考图收下，语义从
	// 「首尾帧」变成「参考图」，属于静默错交付（与豆包那路同一口径）。
	if hasFrameMedia(body) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：请求带首尾帧，保持 %s 原链路", "kivo→flash", sourceModel))
		return false
	}

	// 素材条数：上限与能力表**同源**（megabyai.MaterialLimitsFor），
	// 不在中间件另抄一份数字 —— 改上限时两处漂了就会「本地放行、上游拒单」。
	images, _ := collectReferenceImages(body, true)
	videos, audios := countKivoMediaByKind(body)

	// 带参考视频的请求**一律不改派**（2026-12-04 审查发现）。
	//
	// 原因不在条数，在**单条时长**：MegaAI 的参考视频单条上限是 15 秒
	// （taskcommon.MaxReferenceVideoSeconds），而 kivo 允许 2–30 秒 ——
	// 客户带一条 20 秒的参考视频时，原链路能跑，改派过去必定被上游拒单。
	// 中间件里探测素材时长要做网络请求（本仓库的约定是路由层不碰网络），
	// 所以只能整体挡下；宁可少省一次差价，也不要把能跑的请求改坏。
	if videos > 0 {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：请求带 %d 段参考视频（目标单条上限 15 秒，无法在改派前探测），保持 %s 原链路",
			"kivo→flash", videos, sourceModel))
		return false
	}
	maxImages, maxVideos, maxAudios := megabyai.MaterialLimitsFor(targetModel)
	if maxImages > 0 && len(images) > maxImages {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：参考图 %d 张超过目标上限 %d 张，保持 %s 原链路",
			"kivo→flash", len(images), maxImages, sourceModel))
		return false
	}
	if maxVideos > 0 && videos > maxVideos {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：参考视频 %d 段超过目标上限 %d 段，保持 %s 原链路",
			"kivo→flash", videos, maxVideos, sourceModel))
		return false
	}
	if maxAudios > 0 && audios > maxAudios {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：参考音频 %d 段超过目标上限 %d 段，保持 %s 原链路",
			"kivo→flash", audios, maxAudios, sourceModel))
		return false
	}

	// 目标模型没有可用渠道 → 不路由（改写后 Distribute 只会用目标模型重选，
	// 不会退回源渠道，客户会直接撞 503）。
	if !channelAvailabilityProbe(c, targetModel) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 %s 改派：目标 %s 在当前分组没有可用渠道，保持 %s 原链路",
			"kivo→flash", targetModel, sourceModel))
		return false
	}

	// 只换两个字段：model（Distribute 凭它选渠道）与 resolution（flash 只有 720p）。
	// 素材 / 时长 / 比例原样透传 —— MegaAI 的 adaptor 自己从 CaptureTaskRequestParams
	// 捕获的那份请求里读 media、duration、ratio，形状本来就是它认的。
	rewritten := make(map[string]interface{}, len(body)+2)
	for key, value := range body {
		rewritten[key] = value
	}
	rewritten["model"] = targetModel
	rewritten["resolution"] = "720p"

	if !applyRewrittenBody(c, rewritten, sourceModel) {
		return false
	}

	// 计费按**客户原始档位**（免费升级到 720p 不加价），与豆包那一路同口径。
	rawResolution, rawSize, rawMetadataResolution := sourceResolutionInputs(body)
	setRouteBillingContext(c, seconds,
		youzanwan3.RouteBillingSizeRatioForRequest(
			sourceModel, rawResolution, rawSize, rawMetadataResolution))

	logger.LogInfo(c, fmt.Sprintf(
		"条件路由：%s 改派到 %s（MegaAI；仍按 %s 按秒，%d 秒，交付 %s→720p）",
		sourceModel, targetModel, sourceModel, seconds,
		resolutionTierLabel(originalTier)))
	return true
}

// kivoFlashSecondsWindowLabel 把 flash 那一路的时长窗口渲染成日志里的一句话。
func kivoFlashSecondsWindowLabel() string {
	return secondsWindowLabel(
		seedanceroute_setting.KivoSeedance25FlashMinSeconds(),
		seedanceroute_setting.KivoSeedance25FlashMaxSeconds())
}

// resolutionTierLabel 给日志用：客户原始档位（空串 = 未指定）。
func resolutionTierLabel(tier string) string {
	if strings.TrimSpace(tier) == "" {
		return "未指定"
	}
	return tier
}

// countKivoMediaByKind 数出请求里参考视频 / 参考音频的段数。
//
// 与 megabyai 的 buildMegabyaiMedia 读同一批字段（顶层 media 数组 +
// Images/Videos/Audios 与单数形式），只数不搬 —— 改派前的挡板只需要条数。
// 素材类型别名已在调用方归一（image/video/audio → reference_*）。
func countKivoMediaByKind(body map[string]interface{}) (videos int, audios int) {
	var req relaycommon.TaskSubmitReq
	raw, err := common.Marshal(body)
	if err != nil || common.Unmarshal(raw, &req) != nil {
		return 0, 0
	}
	for _, item := range req.Media {
		switch strings.TrimSpace(item.Type) {
		case "reference_video", "video":
			videos++
		case "reference_audio", "audio":
			audios++
		}
	}
	videos += len(req.Videos)
	if strings.TrimSpace(req.Video) != "" {
		videos++
	}
	audios += len(req.Audios)
	if strings.TrimSpace(req.Audio) != "" {
		audios++
	}
	return videos, audios
}
