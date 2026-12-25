package middleware

// ════════════════════════════════════════════════════════════════════════════
// 促销族（seedance2.5-特惠）常驻改派 + 自营短档（2026-11-23 老板口径）
// ════════════════════════════════════════════════════════════════════════════
//
// 这是**复用现有开关**的两段补丁，不新开一套规则引擎：
//
//	① 常驻改派（本文件 tryPromoResidentRoute）
//	   source_overrides[特惠].promo_resident_model = "wan3.0-video-tj"
//	   → 前面所有规则都没命中的请求（带参考视频/音频、带首尾帧、未传时长）
//	     落客美 tj 执行；计费仍按 seedance2.5-特惠（720P ¥0.20/秒）。
//	② 自营短档（本文件 tryPromoShortOwnRoute）
//	   promo_short_own_enabled = true
//	   → ≤15 秒 + 9:16 的请求改派 sd-seedance-2.0fast（漫屋 ch20，自营）。
//
// 另外两段**完全复用**既有规则，只改阈值与文案（见 seedance_route.go）：
//
//	> 15 秒 → seedance-2-5        ← 规则一 + seconds_trigger_seconds=15
//	≤ 15 秒 → seedance-2-0-fast   ← 规则六豆包 Fast + short_trigger_seconds=15
//
// 为什么常驻改派要排在**所有规则之后**：它是「兜底」，不是「优先级」。
// 带参考视频的请求在规则一/六/九那里都会被判「不路由」（目标链路丢素材），
// 最后落到这里才有意义；排在前面会把 30 秒的长单也钉在常驻，白丢成本优化。
//
// 为什么自营短档排在**规则六之前**：规则六豆包 Fast 的目标同样接住 ≤15 秒，
// 先判自营档才能让开关真正生效（否则永远被 Fast 抢走）。
//
// 满血档（tryPromoShortFullRoute，2026-11-25）与自营短档是**三选一**关系：
// 满血档 / 自营短档 / 都不勾 → 豆包 Fast。写入口互斥；读侧先判自营档
// （9:16 归它），满血档接其余比例，落哪一条始终是确定的。

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel/task/erchun"
	"github.com/QuantumNous/new-api/relay/channel/task/kemeitv"
	"github.com/QuantumNous/new-api/relay/channel/task/youzanwan3"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"

	"github.com/gin-gonic/gin"
)

// promoResidentDeliveryResolution 促销族对客恒定交付 720P。
//
// 源链路（mw-sd2.5-flash）把 480P 请求**升档**到 720P 执行、把 1080P 请求
// 在校验阶段 400 拒掉。改派时必须把「实际交付档」显式写进请求体，
// 否则目标 adaptor 会按客户字面要求降成 480P —— 客户付的是 720P 的钱，
// 拿到 480P 的片（静默降档交付）。
const promoResidentDeliveryResolution = "720P"

// promoResidentSupportedRatios 客美 tj 支持的画幅（取自 kemeitv 常量表）。
//
// 不在表里的写法（21:9 / auto / adaptive）客美会**静默回落 16:9** ——
// 那是替客户钉死画幅，宁可留在源链路（mw 支持 7 档含 21:9 与 auto）。
var promoResidentSupportedRatios = map[string]bool{
	"16:9": true, "9:16": true, "4:3": true, "3:4": true, "1:1": true,
}

// promoResidentHkWan3Ratios 是 hk-wan3 的画幅白名单（上游认 auto，不认 adaptive）。
var promoResidentHkWan3Ratios = map[string]bool{
	"16:9": true, "9:16": true, "4:3": true, "3:4": true, "1:1": true, "auto": true,
}

// promoResidentWan3PxRatios 是 wan3.0-video-px 的具体比例白名单。
//
// ⚠️ px 认 **adaptive**（不是 hk-wan3 / mw 的 auto），且没有 21:9。
// adaptive 是「档位名」不是具体比例，normalizeRatioText 会给空串，
// 所以它不在本表里判定 —— 由 promoResidentSlotRatioAllowed 单独放行，
// 写在这里反而是一行永远走不到的代码。
var promoResidentWan3PxRatios = map[string]bool{
	"16:9": true, "9:16": true, "4:3": true, "3:4": true, "1:1": true,
}

// promoResidentZSeedance26Ratios 是 z-seedance-2.6 的画幅白名单（SD 家族六档）。
//
// 与 kivo 同口径：含 21:9，**不含** auto / adaptive（档位名由
// promoResidentSlotRatioName 单独挡住）。
var promoResidentZSeedance26Ratios = map[string]bool{
	"16:9": true, "9:16": true, "4:3": true, "3:4": true, "1:1": true, "21:9": true,
}

// promoResidentRatioAllowed 按目标链接各自的白名单判断画幅能否改派。
//
// 为什么要按目标分：常驻目标换过四次货（客美 tj / 二春 / hk-wan3 / px），
// 四家的画幅词表并不一致（auto vs adaptive、有没有 21:9）。用一张通用表
// 判断会出现「路由层放行、目标链路静默回落」的静默改画幅。
func promoResidentRatioAllowed(target, normalized string) bool {
	switch strings.TrimSpace(target) {
	case seedanceroute_setting.PromoResidentWan3PxModel:
		return promoResidentWan3PxRatios[normalized]
	case seedanceroute_setting.PromoResidentZSeedance26Model:
		return promoResidentZSeedance26Ratios[normalized]
	case seedanceroute_setting.Wan3HkModel:
		return promoResidentHkWan3Ratios[normalized]
	default:
		return promoResidentSupportedRatios[normalized]
	}
}

// promoResidentSlotRatioName 取出请求里的「档位名」画幅（auto / adaptive）。
//
// 为什么单独判：normalizeRatioText **故意**不认这两个词（它们不是具体比例，
// 返回空串），于是画幅闸对它们整条跳过 —— 改派到不认这个词的目标，目标
// adaptor 会静默回落 16:9，客户拿到的是被替掉的画幅。换成 px 之前常驻是
// hk-wan3（认 auto），所以这条闸是换目标才暴露出来的。
func promoResidentSlotRatioName(body map[string]interface{}) (string, bool) {
	raws := make([]string, 0, 4)
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		for _, key := range []string{"ratio", "aspect_ratio"} {
			if value, ok := metadata[key].(string); ok {
				raws = append(raws, value)
			}
		}
	}
	for _, key := range []string{"ratio", "aspect_ratio"} {
		if value, ok := body[key].(string); ok {
			raws = append(raws, value)
		}
	}
	for _, raw := range raws {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "auto" || name == "adaptive" {
			return name, true
		}
	}
	return "", false
}

// promoResidentTargetSlotRatios 返回目标链路认的**档位名**画幅。
//
// px 只认 adaptive；hk-wan3 只认 auto；其余目标（客美 / 二春 / mw）用空集 ——
// 说不清就留在源链路，宁可少改派一次，也不替客户钉死画幅。
func promoResidentTargetSlotRatios(target string) map[string]bool {
	switch strings.TrimSpace(target) {
	case seedanceroute_setting.PromoResidentWan3PxModel:
		return promoResidentWan3PxSlots
	case seedanceroute_setting.Wan3HkModel:
		return promoResidentHkWan3Slots
	default:
		return nil
	}
}

var (
	// promoResidentWan3PxSlots / promoResidentHkWan3Slots 见 promoResidentTargetSlotRatios。
	promoResidentWan3PxSlots = map[string]bool{"adaptive": true}
	promoResidentHkWan3Slots = map[string]bool{"auto": true}
)

// promoResidentDefaultSeconds 源链路未传时长时的缺省（mw-sd2.5-flash 文档 5 秒，
// 与对外下界同值）。客美 tj 的缺省也是 5 秒，显式写下来才不会随任何一边改而漂。
const promoResidentDefaultSeconds = 5

// tryPromoResidentRoute 把「没被其它规则接走」的促销族请求改派到常驻模型。
//
// 返回 true = 已改派（调用方直接 return）。
func tryPromoResidentRoute(
	c *gin.Context,
	body map[string]interface{},
	sourceModel string,
	billingOriginModel string,
) bool {
	// 按次档（seedance2.5-活动）不参与：它是一口价商品，常驻改派会把它乘成天价。
	// 判据走能力组，与计费链同源。
	if constant.IsSeedance25PerCall(sourceModel) {
		return false
	}
	target := seedanceroute_setting.PromoResidentModelFor(sourceModel)
	if target == "" {
		// 没配常驻改派：保持原链路（与加这个字段之前逐字节一致）。
		return false
	}
	return reroutePromoToResidentTarget(c, body, sourceModel, billingOriginModel, target, false)
}

// reroutePromoToResidentTarget 是「按有赞/客美常驻契约改写并改派到 target」的共用实现。
//
// 常驻改派（tryPromoResidentRoute）与 2.5 特惠手动优先（tryPromo25ManualRoute）
// 共用同一套闸门（1080P / 画幅白名单 / 首尾帧语义 / 目标素材校验器 / 渠道可用性 /
// 时长下限）与改写方式（交付恒 720P、计费按源模型口径）。manual=true 时只调整日志文案，
// 让排查时能分清「运营手动点的」与「常驻规则自动落的」。
func reroutePromoToResidentTarget(
	c *gin.Context,
	body map[string]interface{},
	sourceModel string,
	billingOriginModel string,
	target string,
	manual bool,
) bool {
	// 1080P：源链路本来就会 400（mw 只有 480p/720p），改派过去反而降档交付。
	// 交给源链路 fail-loud，客户拿到的是「该分辨率不支持」而不是「静默变 720P」。
	if sourceResolutionTier(body) == "1080P" {
		logger.LogInfo(c, "条件路由跳过常驻改派：请求指定 1080P，源链路不支持（由其 fail-loud）")
		return false
	}

	// 画幅闸门：客美不认 21:9 / auto / adaptive，会静默回落 16:9。
	if ratio, hasRatio := resolveRequestRatio(body); hasRatio {
		normalized := normalizeRatioText(ratio)
		if !promoResidentRatioAllowed(target, normalized) {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过常驻改派：画幅 %s 在 %s 的档位表里没有对应项（会回落 16:9），保持源链路",
				ratio, target))
			return false
		}
	}
	// 画幅闸（档位名）：auto / adaptive 不是具体比例，resolveRequestRatio 直接
	// 判成「没传画幅」，上面那道闸整条跳过 —— 必须单独判一次。
	// 目标不认这个词（px 不认 auto，hk-wan3 不认 adaptive），改派过去就会被目标
	// adaptor 静默回落 16:9；此时把请求原样留给源链路才不改变客户画幅。
	if slotRatio, isSlotRatio := promoResidentSlotRatioName(body); isSlotRatio {
		if !promoResidentTargetSlotRatios(target)[slotRatio] {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过常驻改派：画幅 %s 不是 %s 认的档位名（会回落 16:9），保持源链路",
				slotRatio, target))
			return false
		}
	}

	// 首尾帧闸门：目标链路必须真的支持「首帧/尾帧」语义。
	//
	// 客美 tj / hk-wan3 把 first_frame / last_frame 当独立角色发给上游；
	// 二春（wan3-新大陆）的 adaptor 把它们归到 input_images（普通参考图）——
	// 改派过去客户要的「首帧」会静默变成「参考图」。
	// 2026-12-01 常驻目标两次换货时补的闸：目标不支持就留在源链路
	// （mw-sd2.5-flash 原生支持首尾帧）。
	if hasFrameMedia(body) && !promoResidentTargetKeepsFrames(target) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过常驻改派：请求带首尾帧，目标 %s 不保留首帧/尾帧语义，保持源链路", target))
		return false
	}
	// 只有首帧的目标（wan3.0-video-px）：带尾帧过去会被上游拒单，且客户的
	// 「结尾画面」诉求整条丢失。留在源链路（mw-sd2.5-flash 首尾帧都收）。
	if hasLastFrameMedia(body) && !promoResidentTargetKeepsLastFrame(target) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过常驻改派：请求带尾帧，目标 %s 只支持首帧，保持源链路", target))
		return false
	}

	// 素材闸门：直接用**目标链路自己**的校验器判，不另写一套。
	// 素材上限 / 首尾帧 / MIME / 单文件大小都在它里面；不通过就留在源链路。
	// 2026-12-01 常驻目标从客美 tj 换成 wan3-新大陆（二春），校验器跟着换 ——
	// 客美的校验器不查 MIME 与单文件体积，用它放行再让二春在上传阶段拒，
	// 客户看到的是「白等一轮 + 一个看不懂的报错」。
	var mediaReq relaycommon.TaskSubmitReq
	if raw, err := common.Marshal(body); err == nil && common.Unmarshal(raw, &mediaReq) == nil {
		if err := promoResidentTargetMediaError(target, mediaReq); err != nil {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过常驻改派：目标链路的素材校验不通过（%v），保持源链路", err))
			return false
		}
	}

	if !channelAvailabilityProbe(c, target) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过常驻改派：目标 %s 在当前分组下没有可用渠道", target))
		return false
	}

	seconds, hasSeconds := extractRequestSeconds(body)
	if !hasSeconds || seconds <= 0 {
		// 未传时长：用源链路缺省（特惠 = 5 秒）显式落盘，避免目标 adaptor
		// 用自己的缺省值（同样是 5 秒，但显式写下来才不会被将来改动带偏）。
		seconds = promoResidentDefaultSeconds
	}

	// 常驻目标的下限按目标分：客美 5 秒、hk-wan3 4 秒、二春 2 秒。
	// 低于下限改派过去会被目标 adaptor 本地 400，留在源链路让客户照常出片。
	if minSeconds := promoResidentTargetMinSeconds(target); seconds < minSeconds {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过常驻改派：时长 %d 秒低于常驻目标下限 %d 秒，保持源链路",
			seconds, minSeconds))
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
	rewritten["resolution"] = promoResidentDeliveryResolution
	if ratio, hasRatio := resolveRequestRatio(body); hasRatio {
		rewritten["ratio"] = normalizeRatioText(ratio)
	}

	if !applyRewrittenBody(c, rewritten, billingOriginModel) {
		return false
	}
	// 计费按**源模型**口径：目标链路的 720P 倍率（客美 1.81 / 二春 1.74 / hk-wan3 1.39）
	// 不覆盖就会把特惠的 ¥0.20/秒 乘成 ¥0.36/秒。秒数**不覆盖** ——
	// 目标 adaptor（youzanwan3 / kemeitv / erchun）都自己算
	// 「生成秒数 + 参考视频秒数」，与 mw 同口径。
	//
	// ⚠️ hk-wan3 例外：它自己的 EstimateBilling 对 hk-wan3 模型名**不并入**参考视频秒
	// （上游不收）。但改派后 billingModelName 取的是**源模型名**（特惠），
	// 所以走的仍是通用分支、参考视频照旧并入 —— 与特惠对客户的计费口径一致。
	setRouteBillingContext(c, 0, sourceModelSizeRatio(sourceModel, promoResidentDeliveryResolution))

	if manual {
		logger.LogInfo(c, fmt.Sprintf(
			"手动路由：2.5 特惠手动优先，改派 %s → %s（有赞契约，%d 秒，交付 720P，计费仍按 %s）",
			sourceModel, target, seconds, billingOriginModel))
	} else {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由：未命中其它规则，改派 %s → %s（常驻链路，%d 秒，计费仍按 %s）",
			sourceModel, target, seconds, sourceModel))
	}
	return true
}

// promoResidentTargetMediaError 用**常驻目标自己的**素材校验器判一次。
//
// 不另写一套判据：素材上限 / 首尾帧 / MIME 白名单 / 单文件体积都在目标
// adaptor 里，两套判据迟早漂。
//
// 2026-12-01 常驻目标从客美 tj 换成 wan3-新大陆（二春）时，这里必须一起换：
// 客美的校验器不查 MIME 与单文件大小，拿它放行会让二春在上传阶段拒，
// 客户看到的是「白等一轮 + 一个不懂的报错」。
func promoResidentTargetMediaError(target string, req relaycommon.TaskSubmitReq) error {
	switch strings.TrimSpace(target) {
	case seedanceroute_setting.Wan3XindaluTargetModel:
		return erchun.ValidateIncomingMedia(req)
	case seedanceroute_setting.Wan3HkModel:
		// hk-wan3 在 youzan 渠道（type 63）里，用自己的素材契约：
		// 图 10 / 视频 5 / 音频 5 / 合计 20，首尾帧与参考素材互斥，只收公网 http(s)。
		return youzanwan3.ValidateIncomingMedia(req, seedanceroute_setting.Wan3HkModel)
	case seedanceroute_setting.PromoResidentWan3PxModel:
		// wan3.0-video-px 与 hk-wan3 同渠道同协议（type 63），但**只收首帧、
		// 不收尾帧**（见 youzanwan3.validateMedia 的 px 分支）。用目标链路自己的
		// 校验器判，避免「路由层放行、adaptor 在提交阶段才 400」。
		return youzanwan3.ValidateIncomingMedia(req, seedanceroute_setting.PromoResidentWan3PxModel)
	case seedanceroute_setting.PromoResidentZSeedance26Model:
		// z-seedance-2.6 同在有赞渠道（type 63），但契约是 SD2.6 Flash：
		// 图 10 / 视频 5 / 音频 5 / 合计 20、不收首尾帧、只收公网 http(s)。
		return youzanwan3.ValidateIncomingMedia(req, seedanceroute_setting.PromoResidentZSeedance26Model)
	default:
		return kemeitv.ValidateIncomingMedia(req)
	}
}

// promoResidentTargetKeepsFrames 判断常驻目标是否保留「首帧/尾帧」语义。
//
// 二春（wan3-新大陆）把 first_frame / last_frame 归到 input_images（普通参考图），
// 改派过去是静默降级；客美与 hk-wan3 都当独立角色发上游。
func promoResidentTargetKeepsFrames(target string) bool {
	switch strings.TrimSpace(target) {
	case seedanceroute_setting.Wan3XindaluTargetModel:
		return false
	case seedanceroute_setting.PromoResidentZSeedance26Model:
		// z-seedance-2.6 只收 reference_image / reference_video / reference_audio，
		// first_frame / last_frame 会被目标 adaptor 本地 400；源链路（mw-sd2.5-flash）
		// 原生支持首尾帧，所以带帧的请求留在源链路，不降级也不制造 400。
		return false
	default:
		return true
	}
}

// promoResidentTargetKeepsLastFrame 判断常驻目标是否保留「尾帧」语义。
//
// 与 KeepsFrames 分开：wan3.0-video-px **支持首帧、不支持尾帧**（上游文档），
// 用同一个 bool 表达会二选一地错——说 true 就把尾帧发进一个不认尾帧的上游
// （建单被拒），说 false 就把只带首帧的请求也挡回源链路（白丢成本优势）。
func promoResidentTargetKeepsLastFrame(target string) bool {
	switch strings.TrimSpace(target) {
	case seedanceroute_setting.PromoResidentWan3PxModel:
		return false
	case seedanceroute_setting.PromoResidentZSeedance26Model:
		return false
	default:
		return true
	}
}

// promoResidentTargetMinSeconds 是各常驻目标自己的时长下限（秒）。
//
// 数值与目标 adaptor 的常量对齐：客美 5、hk-wan3 4、二春 2。
// 低于下限改派过去会被目标 adaptor 本地 400 —— 那是「路由层制造的回归」。
func promoResidentTargetMinSeconds(target string) int {
	switch strings.TrimSpace(target) {
	case seedanceroute_setting.Wan3HkModel:
		return 4
	case seedanceroute_setting.PromoResidentWan3PxModel:
		// px 上游 2–30 秒（比 hk-wan3 的 4 秒更宽）。
		return 2
	case seedanceroute_setting.Wan3XindaluTargetModel:
		return 2
	case seedanceroute_setting.PromoResidentZSeedance26Model:
		// 目标上游 4–30 秒，但特惠这个源商品对客售卖下界是 5 秒（promoMinDuration）：
		// 4 秒请求留在源链路 fail-loud，不因改派放宽源商品的售卖口径。
		return 5
	default:
		return kemeitv.MinDurationSeconds
	}
}

// tryPromoShortOwnRoute 把「≤15 秒 + 9:16」的促销族请求改派到自营 sd- 档。
//
// 返回 true = 已改派（调用方直接 return）。
func tryPromoShortOwnRoute(
	c *gin.Context,
	body map[string]interface{},
	sourceModel string,
	billingOriginModel string,
) bool {
	if !seedanceroute_setting.PromoShortOwnEnabledFor(sourceModel) {
		return false
	}
	// 按次档（活动版）不参与短时长分流：它固定 30 秒一口价。
	if constant.IsSeedance25PerCall(sourceModel) {
		return false
	}

	seconds, ok := extractRequestSeconds(body)
	if !ok {
		// 未传时长不在路由层替客户做「这算短任务」的决定（与规则十同口径）。
		return false
	}
	if seconds < seedanceroute_setting.PromoShortOwnMinSeconds ||
		seconds > seedanceroute_setting.PromoShortOwnMaxSeconds {
		// 越界（<4 或 >15）不路由，不做就近吸附 —— 吸附是静默改档。
		return false
	}

	// 9:16 是硬条件（老板口径「这个模型必须是 9:16 的才路由」）。
	// 没传比例时不路由：源链路缺省是 16:9，改派过去会被钉成 9:16。
	ratio, hasRatio := resolveRequestRatio(body)
	if !hasRatio || normalizeRatioText(ratio) != seedanceroute_setting.PromoShortOwnRatio {
		return false
	}

	// 参考音视频 / 首尾帧：自营档只认参考图（改派过去是静默丢素材）。
	if requestHasReferenceAudioVideo(body) || hasFrameMedia(body) {
		return false
	}
	images, unsupported := collectReferenceImagesInternal(body, false, true)
	if unsupported {
		return false
	}
	// 0 张参考图不能进自营短档：该档（sd-seedance-2.0fast → 漫屋 tiktok fast）
	// 在 Worker 侧只开放「参考图转视频」，纯文生视频会被拒单
	// （2026-12-18 生产任务 5170 / 请求 20261218100754…：客户用 2.5 特惠发
	// 0 图文生视频，被改派后失败「必须加至少 1 张参考图」）。
	// 跳过这里后由后续规则接手（豆包 Fast 接受纯文生视频）。
	if len(images) == 0 {
		logger.LogInfo(c, "条件路由跳过自营短档：0 张参考图（该档只接参考图转视频）")
		return false
	}
	if len(images) > seedanceroute_setting.PromoShortOwnMaxImages {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过自营短档：参考图 %d 张超过该链路上限 %d 张",
			len(images), seedanceroute_setting.PromoShortOwnMaxImages))
		return false
	}

	// 目标档由配置决定（快档 / 标准档，2026-12-05）：两档能力口径一致
	// （固定 720p / 9:16 / 4–15 秒 / 参考图 ≤9 张），闸门对两档同时成立，
	// 所以只需换名字，不用另写一套判据。
	target := seedanceroute_setting.PromoShortOwnTargetModelFor(sourceModel)
	if !channelAvailabilityProbe(c, target) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过自营短档：目标 %s 在当前分组下没有可用渠道", target))
		return false
	}

	// 参考图必须抬到**目标 adaptor 的白名单字段**（manwu 只读顶层
	// input_reference / images 等别名，不读 metadata.media / metadata.input.media）。
	//
	// 2026-11-24 A 机事故：原实现只换 model / resolution / ratio / seconds，
	// 图还留在 ArcReel 发来的 metadata.input.media（有赞 Wan3 形状）里 ——
	// manwu 日志 `source=<none> count=0`，Worker 判「TikTok 图生视频至少需要
	// 1 张参考图」，任务直接失败，客户看到「提供了图片，却显示没有图」。
	//
	// 剥掉全部素材源位置与整块 metadata，与 rewriteBodyForCapcut 同口径：
	// 图统一收到顶层 input_reference，源位置留副本会让读 metadata.media 的
	// 目标同图投两次；比例/分辨率已显式落到顶层，metadata 没有保留价值。
	rewritten := make(map[string]interface{}, len(body)+3)
	for key, value := range body {
		switch key {
		case "model", "metadata":
			continue
		case "media", "images", "image", "input_reference", "reference_images",
			"reference_image", "image_url", "image_urls", "imageUrl", "imageUrls",
			"referenceImage", "referenceImages", "input_images", "inputImages",
			"inputReference":
			continue
		}
		rewritten[key] = value
	}
	rewritten["model"] = target
	if len(images) > 0 {
		rewritten["input_reference"] = images
	}
	rewritten["resolution"] = promoResidentDeliveryResolution
	rewritten["ratio"] = seedanceroute_setting.PromoShortOwnRatio
	rewritten["seconds"] = strconv.Itoa(seconds)

	if !applyRewrittenBody(c, rewritten, billingOriginModel) {
		return false
	}
	// 计费仍按源模型：秒数由路由层钉死（自营 adaptor 不给 seconds，
	// 漏记就会按 1 秒收费）；size 倍率按源模型 720P 口径（特惠 = 1.0）。
	setRouteBillingContext(c, seconds, sourceModelSizeRatio(sourceModel, promoResidentDeliveryResolution))

	_ = strings.TrimSpace(sourceModel)
	logger.LogInfo(c, fmt.Sprintf(
		"条件路由：命中自营短档（%d 秒，%s），改派 %s → %s（计费仍按 %s）",
		seconds, seedanceroute_setting.PromoShortOwnRatio, sourceModel, target, billingOriginModel))
	return true
}

// tryPromoShortFullRoute 把「≤15 秒」的促销族请求改派到豆包标准版 seedance-2-0。
//
// 返回 true = 已改派（调用方直接 return）。
//
// 与自营短档的关系：三选一互斥（满血档 / 自营短档 / 都不勾 → 豆包 Fast）。
// 调用方先判自营档 —— 配置被手改到两个都开时，9:16 归自营档，
// 这里只接它接不住的其它比例。
func tryPromoShortFullRoute(
	c *gin.Context,
	body map[string]interface{},
	sourceModel string,
	billingOriginModel string,
) bool {
	if !seedanceroute_setting.PromoShortFullEnabledFor(sourceModel) {
		return false
	}
	// 按次档（活动版）不参与短时长分流：它固定 30 秒一口价。
	if constant.IsSeedance25PerCall(sourceModel) {
		return false
	}

	seconds, ok := extractRequestSeconds(body)
	if !ok {
		// 未传时长不在路由层替客户做「这算短任务」的决定（与规则十同口径）。
		return false
	}
	if seconds < seedanceroute_setting.PromoShortFullMinSeconds ||
		seconds > seedanceroute_setting.PromoShortFullMaxSeconds {
		// 越界（<4 或 >15）不路由，不做就近吸附 —— 吸附是静默改档。
		return false
	}

	// 参考音视频 / 首尾帧：豆包官网只认参考图（改派过去是静默丢素材）。
	if requestHasReferenceAudioVideo(body) || hasFrameMedia(body) {
		return false
	}

	// 标准版**固定 720p**：显式 480P/1080P 改派过去会被 adaptor 本地 400。
	// 这两档留给三档全支持的豆包 Fast，不替客户静默钉成 720p。
	if tier := sourceResolutionTier(body); tier == "480P" || tier == "1080P" {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过满血档：请求指定 %s，豆包标准版固定 720p（留给豆包 Fast）", tier))
		return false
	}

	target := seedanceroute_setting.DefaultPromoShortFullModel
	if !channelAvailabilityProbe(c, target) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过满血档：目标 %s 在当前分组下没有可用渠道", target))
		return false
	}

	// 与豆包 Fast 同一条改写路径：参考图从 media / metadata.input.media 抬到
	// 顶层 input_reference，比例/秒数落顶层并整块剥掉 metadata。
	// **不能只换 model 原样透传**：manwu 只读顶层白名单字段，素材留在
	// metadata 里会被静默丢弃（2026-11-25 任务 4047 丢图事故）。
	rewritten, routed := rewriteBodyForDoubaoWithDuration(
		c, body, seedanceroute_setting.Policy{}, target, seconds)
	if !routed {
		return false
	}
	if !applyRewrittenBody(c, rewritten, billingOriginModel) {
		return false
	}
	// 计费仍按源模型：秒数由路由层钉死（标准版 adaptor 不给 seconds，
	// 漏记就会按 1 秒收费）；size 倍率按源模型 720P 口径（特惠 = 1.0）。
	setRouteBillingContext(c, seconds,
		sourceModelSizeRatio(sourceModel, shortRouteResolution(body)))

	logger.LogInfo(c, fmt.Sprintf(
		"条件路由：命中满血档（%d 秒），改派 %s → %s（计费仍按 %s）",
		seconds, sourceModel, target, billingOriginModel))
	return true
}

// tryShortFullAfterManualRoute 把手动改派后的 ≤15 秒请求再跳一跳豆包**标准版**
// （seedance-2-0）—— 与促销族的满血档同一条链路、同一个开关。
//
// 为什么需要它（2026-12-04 用户口径「≤15 秒走 2.0，不要走 fast」）：
//
//	短时分流规则都住在 Seedance25TeHuiRoute 里，它们在链路里排在
//	Seedance25ManualRoute **之前**。kivo / T3 / T5 的请求在那一刻还是源模型，
//	既不属于促销族、也不等于精确的 seedance-2-5，全都被跳过；等手动改派
//	把 model 改成 seedance-2-5，那些规则早已跑完 —— 于是 ≤15 秒的请求
//	一直停在 2.5，满血档开关勾着也不生效。
//
// 与 tryPromoShortFullRoute 的差异（三处，都是刻意分开的）：
//
//  1. 闸门用**全局**开关 IsPromoShortFullEnabled，不走 PromoShortFullEnabledFor
//     —— 后者还会查「源模型 belong 于促销族」，而这里的源是 kivo / T3 / T5。
//  2. 计费用 ContextKeyRouteSuppressTaskRatios 屏蔽目标链路倍率：源商品都是
//     **按次**定价，而标准版 adaptor 会按秒计价 —— 不屏蔽就会把一口价乘成
//     「单价 × 秒数」（与规则十一/规则五备选同一口径）。
//  3. 不做 9:16 → 自营短档那一档：那条是促销族的自营货源，手动改派的源商品
//     没有那一路，硬塞过去等于换了另一家供应商。
func tryShortFullAfterManualRoute(
	c *gin.Context,
	body map[string]interface{},
	billingOriginModel string,
) bool {
	if !seedanceroute_setting.IsPromoShortFullEnabled() {
		return false
	}
	seconds, ok := extractRequestSeconds(body)
	if !ok {
		// 与规则十/满血档同口径：没传时长不在路由层替客户做「这算短任务」的决定。
		return false
	}
	if seconds < seedanceroute_setting.PromoShortFullMinSeconds ||
		seconds > seedanceroute_setting.PromoShortFullMaxSeconds {
		// 越界（<4 或 >15）不路由，也不做就近吸附。
		return false
	}
	// 标准版只认参考图：带音视频/首尾帧改派过去是静默丢素材。
	if requestHasReferenceAudioVideo(body) || hasFrameMedia(body) {
		logger.LogInfo(c, "条件路由跳过 ≤15 秒满血档：请求带参考音视频或首尾帧")
		return false
	}
	// 标准版**固定 720p**：显式 480P/1080P 改派过去会被本地 400，
	// 而 2.5 本就支持这两档 —— 留在 2.5，不静默钉成 720p。
	if tier := sourceResolutionTier(body); tier == "480P" || tier == "1080P" {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 ≤15 秒满血档：请求指定 %s，豆包标准版固定 720p（留在 seedance-2-5）", tier))
		return false
	}

	target := seedanceroute_setting.DefaultPromoShortFullModel
	if !channelAvailabilityProbe(c, target) {
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由跳过 ≤15 秒满血档：目标 %s 在当前分组下没有可用渠道", target))
		return false
	}

	rewritten, routed := rewriteBodyForDoubaoWithDuration(
		c, body, seedanceroute_setting.Policy{}, target, seconds)
	if !routed {
		logger.LogInfo(c, "条件路由跳过 ≤15 秒满血档：请求体无法安全转成目标契约")
		return false
	}
	if !applyRewrittenBody(c, rewritten, billingOriginModel) {
		return false
	}
	// 计费由调用方（Seedance25ManualRoute）统一补齐：源商品可能是按次（T3/T5，
	// 需要屏蔽倍率）也可能是按秒（kivo，需要补 seconds + 分辨率倍率）——
	// 在这里一刀切屏蔽会把 kivo 的按秒价压成固定价（少收 15~30 倍）。
	logger.LogInfo(c, fmt.Sprintf(
		"条件路由：手动改派后 ≤15 秒（%d 秒），再改派 %s → %s（豆包标准版，计费仍按 %s 的计价口径）",
		seconds, DefaultDoubaoFastSourceModelForLog, target, billingOriginModel))
	return true
}

// DefaultDoubaoFastSourceModelForLog 只用于日志里标出「上一跳的目标」。
const DefaultDoubaoFastSourceModelForLog = "seedance-2-5"
