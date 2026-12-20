package seedanceroute_setting

// ════════════════════════════════════════════════════════════════════════════
// 促销族（seedance2.5-特惠）常驻改派 + 自营短档（2026-11-23 老板口径）
// ════════════════════════════════════════════════════════════════════════════
//
// 老板口径原文：
//
//	「你把常驻的模型改为 wan3.0-video-tj 这个，然后有任务访问这个模型，
//	 带参考视频的就留在这个模型，否则大于 15 秒的路由到 seedance-2-5，
//	 小于等于 15 秒的路由到 seedance-2-0-fast，然后做一个开关可以手动切换
//	 是否路由到 sd-seedance-2.0fast 这个模型（这个模型必须是 9:16 的才路由）」
//
// 落地方式：**尽量复用已有开关**，只新增两处配置：
//
//	① source_overrides[特惠].promo_resident_model = "hk-wan3"
//	   → 「没有别的规则接手时」的常驻执行链路（本文件）。
//	   （2026-11-23 最初是客美 tj "wan3.0-video-tj"；2026-12-01 先换二春
//	    "wan3-新大陆"，同日再换成 "hk-wan3"：hk-wan3 参考视频不并入计费、
//	    且原生支持首尾帧，对「带参考视频」那批单毛利更高。）
//	② promo_short_own_enabled = true
//	   → ≤15 秒且 9:16 的请求走自营 sd-seedance-2.0fast（本文件）。
//
// 其余三段全部沿用现有开关，语义只是**改了阈值/文案**：
//
//	> 15 秒 → seedance-2-5        ← 规则一（seconds_rule_enabled + seconds_trigger_seconds=15）
//	≤ 15 秒 → seedance-2-0-fast   ← 规则六豆包 Fast（short_fast_enabled + short_trigger_seconds=15）
//	带参考视频/音频/首尾帧        ← 什么规则都不命中 → 落回常驻链路（②之外的兜底）
//
// 为什么常驻要用 source_overrides 里的**模型名**而不是一个 bool：只有特惠要走
// 客美 tj，活动版（按次 ¥4.5/次）必须留在自己的链路；用「该源模型的常驻目标」
// 表达，活动版不配这个字段就天然不受影响，不需要在中间件里写死模型名。

const (
	// DefaultPromoResidentModel 常驻执行模型。
	//
	// 2026-12-01 用户口径两次：先用 **wan3-新大陆**（「成本更低」），
	// 同日又改为 **hk-wan3**（「这个更好」）。
	//
	// **2026-12-05 改为 wan3.0-video-px**：hk-wan3 按秒计费（720P ¥0.21/秒），
	// 30 秒成本 ¥6.30；px 是**按条**（720P ¥3.5/条，与时长无关），同样 720P/30 秒
	// 只要 ¥3.5 —— 常驻接的又主要是长单，省 44%。
	//
	// 四个候选的成本/能力对比（元，720P 交付档，按 30 秒生成 + 5 秒参考视频算）：
	//
	//	客美 tj     0.25/秒，参考视频并入计费，支持首尾帧   → ¥8.75
	//	wan3-新大陆  0.192/秒，参考视频并入计费，首尾帧当参考图 → ¥6.72
	//	hk-wan3     0.21/秒，参考视频不并入计费，支持首尾帧   → ¥6.30
	//	wan3.0-video-px 3.5/条，参考视频不额外收费，**只有首帧** → ¥3.50
	//
	// ⚠️ px 是「限量」货源（上游额度每天 9 点刷新），额度用完即拒单 ——
	// 这是保可用性的兜底链路，不是无限供货的主链路。
	// ⚠️ 换目标时三样必须一起换：校验器、首尾帧闸、时长下限与比例白名单，
	// 见 middleware/seedance_route_promo_resident.go 的 promoResidentTarget* 系列。
	DefaultPromoResidentModel = PromoResidentWan3PxModel

	// PromoResidentWan3PxModel 是有赞 wan3.0-video-px 的对外名（= 上游 ID）。
	//
	// 与 adaptor 的 youzanwan3.wan30PxModel 同值。分两处写是因为
	// setting 包不能 import relay（否则成 import 环），两边都只是字符串常量，
	// 改了任一处都要同步另一处（单测锁住）。
	PromoResidentWan3PxModel = "wan3.0-video-px"

	// PromoResidentZSeedance26Model 是有赞 z-seedance-2.6 的对外名（= 上游 ID）。
	//
	// 2026-12-20 起促销族母本（seedance2.5-特惠）的常驻目标：所有特惠请求
	// 全量改派到它，不再落豆包 / 客美 / hk-wan3。与 adaptor 的
	// youzanwan3.zSeedance26Model 同值（setting 不能 import relay）。
	PromoResidentZSeedance26Model = "z-seedance-2.6"

	// DefaultPromoShortOwnModel 自营短档（漫屋 ch20：固定 720p / 9:16 /
	// 4–15 秒 / **9 张**参考图）。
	DefaultPromoShortOwnModel = "sd-seedance-2.0fast"

	// DefaultPromoShortFullModel 满血档（漫屋 ch20：豆包官网 Seedance 2.0
	// **标准版**，固定 720p / 4–15 秒，按秒 ¥0.25）。
	DefaultPromoShortFullModel = "seedance-2-0"

	// PromoShortFullMinSeconds / MaxSeconds 满血档的物理时长区间。
	//
	// 2026-11-22 用户口径：标准版只到 15 秒（Fast 才是 4–30）。
	// 越界不路由（落豆包 Fast），不做就近吸附 —— 吸附是静默改档。
	PromoShortFullMinSeconds = 4
	PromoShortFullMaxSeconds = 15

	// PromoShortOwnRatio 自营档只在 9:16 时启用（老板口径「必须是 9:16 才路由」）。
	// 自营档物理上固定 9:16，别的比例改派过去会被钉成 9:16 —— 那是静默改画幅。
	PromoShortOwnRatio = "9:16"

	// PromoShortOwnMinSeconds / MaxSeconds 自营档的物理时长区间。
	// 越界不路由（落豆包 Fast），不做就近吸附 —— 吸附是静默改档。
	PromoShortOwnMinSeconds = 4
	PromoShortOwnMaxSeconds = 15

	// PromoShortOwnMaxImages 自营档的参考图上限（Manwu 契约 **9 张**）。
	//
	// ⚠️ 2026-11-22 官网真机取证（Video 档上传弹层原文）：
	//   "Upload up to 12 reference files, with a maximum of 9 images, 3 videos,
	//    and 3 audio clips"
	// 旧值 4 读的是 **Agent 档**文案（"Upload up to 4 images"），两档不同。
	//
	// 目标 adaptor 的 tiktokMaxReferenceImages 也是 9 —— 路由层必须与它同值：
	// 这里写小了，9 张的请求会被挡回豆包 Fast（客户按 9 张准备素材，
	// 却永远拿不到自营档）；写大了会让请求在白等一轮后才被 adaptor 400。
	PromoShortOwnMaxImages = 9
)

// PromoResidentModelFor 返回该源模型的常驻改派目标（空 = 不改派，走源链路）。
//
// 只读 source_overrides[模型].promo_resident_model：没有这个字段的源模型
// （活动版）保持原链路，不存在「跟着母本一起被改派」的连带风险。
func PromoResidentModelFor(sourceModel string) string {
	mu.RLock()
	defer mu.RUnlock()
	override, ok := current.overrideFor(sourceModel)
	if !ok {
		return ""
	}
	return trimModelName(override.PromoResidentModel)
}

// PromoShortOwnTargetModel 返回自营短档当前的目标模型。
//
// 空值 / 未知名字一律回落快档 `sd-seedance-2.0fast` —— 与加配置字段之前
// 完全一致（升级当天不会被旧 JSON 带偏）。名字合法性在写入入口校验，
// 读侧不再二次纠错，避免「配置写错但请求静默改了另一档」。
func PromoShortOwnTargetModel() string {
	mu.RLock()
	defer mu.RUnlock()
	if model := trimModelName(current.PromoShortOwnModel); model != "" {
		return model
	}
	return DefaultPromoShortOwnModel
}

// PromoShortOwnTargetModelFor 判断该源模型的短档实际目标（预留按源模型覆盖）。
//
// 当前只有全局一档；按源模型覆盖要等真实需求出现再做，先给同一口径的入口，
// 避免路由层将来直接读 current 字段而绕过默认回落。
func PromoShortOwnTargetModelFor(_ string) string {
	return PromoShortOwnTargetModel()
}

// WithPromoShortOwnModel 返回「把自营短档目标设成 model」的策略副本（不落库）。
//
// 空串 = 恢复默认快档。打开自营短档时一并落目标，避免「先开开关（仍走 fast）
// 再改档」中间那一瞬的路由抖动。
func WithPromoShortOwnModel(model string) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.PromoShortOwnModel = trimModelName(model)
	out.UpdatedAt = nowUnix()
	return out
}

// PromoShortOwnEnabled 判断「≤阈值 且 9:16 → 自营 sd- 档」这条分支是否启用。
func PromoShortOwnEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.PromoShortOwnEnabled
}

// PromoShortOwnEnabledFor 判断该源模型是否走自营短档分支。
//
// 与其它短时长分支同一口径：还要过按源模型的 short_rule_enabled，
// 否则「打开按钮」会顺带把按次档（活动版）也带进短时长链路。
func PromoShortOwnEnabledFor(sourceModel string) bool {
	mu.RLock()
	defer mu.RUnlock()
	if !promoShortOwnReadyFor(current, sourceModel) {
		return false
	}
	if override, ok := current.overrideFor(sourceModel); ok && override.PromoShortOwnEnabled != nil {
		return *override.PromoShortOwnEnabled
	}
	return true
}

// WithPromoShortOwnEnabled 返回「把自营短档开关设成 enabled」的策略副本（不落库）。
//
// ⚠️ 打开自营短档时顺手关掉满血档：两者三选一互斥（都不勾 → 豆包 Fast）。
// 只在 enabled=true 时联动 —— 关闭一条往往只是想换另一条，不该顺手全关。
func WithPromoShortOwnEnabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.PromoShortOwnEnabled = enabled
	if enabled {
		out.PromoShortFullEnabled = false
	}
	out.UpdatedAt = nowUnix()
	return out
}

// ApplyPromoShortOwnEnabled 在给定策略副本上设置开关（与其它开关一起落库时用）。
func ApplyPromoShortOwnEnabled(p Policy, enabled bool) Policy {
	p.PromoShortOwnEnabled = enabled
	if enabled {
		p.PromoShortFullEnabled = false
	}
	p.UpdatedAt = nowUnix()
	return p
}

// PromoShortFullEnabledFor 判断该源模型是否走满血档分支。
//
// 与自营短档同口径：还要过按源模型的 short_rule_enabled，否则「打开按钮」
// 会顺带把按次档（活动版）也带进短时长链路。
//
// 两个档位同时打开只可能来自 SQL 手改（写入口互斥）。读侧兜底：
// 中间件先判自营档，9:16 归它；满血档只接它接不住的其它比例。
func PromoShortFullEnabledFor(sourceModel string) bool {
	mu.RLock()
	defer mu.RUnlock()
	if !promoShortFullReadyFor(current, sourceModel) {
		return false
	}
	if override, ok := current.overrideFor(sourceModel); ok && override.PromoShortFullEnabled != nil {
		return *override.PromoShortFullEnabled
	}
	return true
}

// WithPromoShortFullEnabled 返回「把满血档开关设成 enabled」的策略副本（不落库）。
//
// ⚠️ 打开满血档时顺手关掉自营短档：两者三选一互斥（都不勾 → 豆包 Fast）。
func WithPromoShortFullEnabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.PromoShortFullEnabled = enabled
	if enabled {
		out.PromoShortOwnEnabled = false
	}
	out.UpdatedAt = nowUnix()
	return out
}

// ApplyPromoShortFullEnabled 在给定策略副本上设置开关（与其它开关一起落库时用）。
func ApplyPromoShortFullEnabled(p Policy, enabled bool) Policy {
	p.PromoShortFullEnabled = enabled
	if enabled {
		p.PromoShortOwnEnabled = false
	}
	p.UpdatedAt = nowUnix()
	return p
}

// promoShortFullReadyFor 判断满血档分支是否就绪（供 IsAnyRouteEnabled 用）。
func promoShortFullReadyFor(p Policy, sourceModel string) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.PromoShortFullEnabled &&
		p.shortRuleEnabledFor(sourceModel)
}

// IsPromoShortFullEnabled 判断开关本体是否打开（给管理接口/前端状态用）。
func IsPromoShortFullEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.PromoShortFullEnabled
}

// promoResidentConfiguredFor 判断该源模型是否配了常驻改派目标（不看开关）。
//
// 只认 source_overrides 里的字段：常驻改派不是全局开关，
// 它是「这个源模型没被其它规则接走时落到哪个模型」的数据。
func promoResidentConfiguredFor(p Policy, sourceModel string) bool {
	override, ok := p.overrideFor(sourceModel)
	if !ok {
		return false
	}
	return trimModelName(override.PromoResidentModel) != ""
}

// promoShortOwnReadyFor 判断自营短档分支是否就绪（供 IsAnyRouteEnabled 用）。
//
// 与 shortFastReadyFor 同口径：总开关 + 源模型清单 + 按源模型的短时长闸门。
// 漏判会让「按钮打开但中间件早退」变成没有任何报错的静默故障。
func promoShortOwnReadyFor(p Policy, sourceModel string) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.PromoShortOwnEnabled &&
		p.shortRuleEnabledFor(sourceModel)
}

// IsPromoShortOwnEnabled 判断开关本体是否打开（给管理接口/前端状态用）。
func IsPromoShortOwnEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.PromoShortOwnEnabled
}

// PrimarySourceTriggerSeconds 返回**主源模型**的规则一时长下界（秒，0 = 不设下界）。
//
// 给管理快照/前端文案用：豆包卡的副文案写的是「超过 N 秒才改派豆包」，
// 这个 N 必须读真实配置，不能写死 20（2026-11-20 前的旧口径）或 15。
func PrimarySourceTriggerSeconds() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.SecondsTriggerSecondsFor(current.PrimarySourceModel())
}
