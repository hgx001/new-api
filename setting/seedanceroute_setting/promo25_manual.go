package seedanceroute_setting

// ════════════════════════════════════════════════════════════════════════════
// seedance2.5-特惠 手动优先路由（2026-12-25 老板口径）
// ════════════════════════════════════════════════════════════════════════════
//
// 老板诉求：「2.5特惠 这个模型 有哪些路由 模型，帮我设置下可以手动切换模型访问、
// 手动选择优先用哪个模型，参考漫屋的路由按钮」。
//
// 2026-12-25 第二次收敛：去掉豆包 3 档 / wan3.0-video-px / hk-wan3，
// 只保留 3 个按钮并把 `seedance-2.6-flash-m1`（MegaAI，上游 720p ¥0.15/秒，
// 比有赞常驻更便宜）设为**默认**优先目标。
//
// 为什么单独开一组字段，而不复用 TiktokFastReroute*：
//   - 后者源模型写死 sd-seedance-2.0fast，且生产已经打开（默认目标 sd-seedance-2.0mini）；
//     把 2.5 特惠塞进去会跟 TikTok 快档的开关互相干扰。
//
// 语义（与 TikTok 手动改派同一模式）：
//   - 后台开关 Promo25ManualEnabled 打开后，源模型 seedance2.5-特惠 的请求
//     优先改派到 Promo25ManualTarget（请求级 metadata.route_target 可逐单覆盖）；
//   - 手动分支排在所有自动规则与常驻改派（promo_resident_model）之前 ——
//     人工点选的链路不能被自动规则再改写；
//   - 目标物理能力接不住（时长/画幅/素材超限、目标渠道不可用）时，
//     **放弃本次手动改派**、继续走原有规则，绝不硬塞或静默改参数；
//   - target = 源模型自身（seedance2.5-特惠）表示「强制留在原链路（有赞 mw-sd2.5-flash）」，
//     同时跳过常驻改派（不再被改到 promo_resident_model）；
//   - 计费始终按客户请求的源模型口径（applyRewrittenBody 写 RouteOriginModel）。

const (
	// Promo25ManualSourceModel 是本功能管的唯一源模型（促销族母本，按秒计费）。
	Promo25ManualSourceModel = "seedance2.5-特惠"

	// Promo25ManualTargetSeedance26M1 是默认优先目标：MegaAI 的 Seedance 2.6 Flash m1
	//（4–30 秒、480p/720p/1080p、图 10 / 视频 5 / 音频 5）。
	//
	// 2026-12-25 老板口径：加入路由并设为默认。上游 720p ¥0.15/秒，比有赞常驻
	// `z-seedance-2.6` 更便宜；本站对客仍按特惠 ¥0.20/秒（720P）计费。
	Promo25ManualTargetSeedance26M1 = Seedance26FlashM1Model

	// Promo25ManualRequestField 是请求级覆盖字段名（与 TikTok 手动改派同名同口径：
	// metadata 内优先，顶层兜底；只对已打开各自总开关的源模型生效，互不串台）。
	Promo25ManualRequestField = "route_target"
)

// promo25ManualTargetOrder 是后台按钮展示顺序（写入口校验与读侧共用同一张白名单）。
//
// 第一个元素即**默认目标**（只打开开关不传 target 时落到它）。
func promo25ManualTargetOrder() []string {
	return []string{
		Promo25ManualTargetSeedance26M1, // seedance-2.6-flash-m1（MegaAI，默认优先）
		PromoResidentZSeedance26Model,   // z-seedance-2.6（有赞 ch17，当前常驻）
		Promo25ManualSourceModel,        // seedance2.5-特惠（有赞原链路 mw-sd2.5-flash）
	}
}

// Promo25ManualTargets 返回允许手动优先选择的全部目标模型（含原链路自身）。
func Promo25ManualTargets() []string {
	return append([]string(nil), promo25ManualTargetOrder()...)
}

// Promo25ManualDefaultTarget 返回「只打开开关未指定目标」时的默认目标。
func Promo25ManualDefaultTarget() string {
	return promo25ManualTargetOrder()[0]
}

// NormalizePromo25ManualTarget 把目标名归一；不在允许集合里返回空串。
func NormalizePromo25ManualTarget(raw string) string {
	target := trimModelName(raw)
	for _, allowed := range promo25ManualTargetOrder() {
		if target == allowed {
			return target
		}
	}
	return ""
}

// IsPromo25ManualSource 判断当前请求（body.model）是不是本功能管的源商品。
// 注：旧别名 wan3.0-720p-特惠 已被前置 Wan3TehuiAliasRoute 等价改成本模型名。
func IsPromo25ManualSource(model string) bool {
	return trimModelName(model) == Promo25ManualSourceModel
}

// IsPromo25ManualEnabled 判断手动优先总开关是否打开（且配了合法目标）。
func IsPromo25ManualEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.Promo25ManualEnabled && NormalizePromo25ManualTarget(current.Promo25ManualTarget) != ""
}

// Promo25ManualTargetModel 是 option 里配置的默认手动目标，空串 = 未配置。
func Promo25ManualTargetModel() string {
	mu.RLock()
	defer mu.RUnlock()
	return NormalizePromo25ManualTarget(current.Promo25ManualTarget)
}

// ResolvePromo25ManualTarget 返回本次请求应手动改派到的目标。
//
// 优先级：请求级 route_target（合法时）> 后台开关默认目标 > 空串（不改派）。
// 总开关关闭时任何请求级参数都不生效（运营必须能一手停掉手动路由）。
func ResolvePromo25ManualTarget(requested string) string {
	if !IsPromo25ManualEnabled() {
		return ""
	}
	if target := NormalizePromo25ManualTarget(requested); target != "" {
		return target
	}
	return Promo25ManualTargetModel()
}

// WithPromo25ManualRoute 返回「把 2.5 特惠手动优先开关与目标改成给定值」的策略副本（不落库）。
//
// 目标非法时归一成空串；空目标时开关也置 false（不留「开着但没目标」的哑配置）。
func WithPromo25ManualRoute(enabled bool, target string) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	normalized := NormalizePromo25ManualTarget(target)
	out.Promo25ManualTarget = normalized
	out.Promo25ManualEnabled = enabled && normalized != ""
	out.UpdatedAt = nowUnix()
	return out
}
