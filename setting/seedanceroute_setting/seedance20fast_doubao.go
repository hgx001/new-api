// Package seedanceroute_setting 的「seedance-2.0fast 优先豆包 / 关掉直走 m1」开关。
//
// 背景（2026-12-22 用户口径）：
//
//	seedance-2.0fast 是**一个对客商品、两条执行链路**：
//
//	  首选：豆包官网 Seedance 2.0 Fast（manwu ch20，上游真名
//	        doubao-seedance-2-0-fast-260128）
//	  兜底：seedance-2.0-fast-m1（MegaAI ch33，上游 480p ¥0.07 / 720p ¥0.14 元每秒）
//
//	两条链路的对客规格与价格完全一致（4–15 秒、480p/720p、480p ¥0.11 / 720p ¥0.18
//	元每秒），所以「换谁执行」不影响客户账单，只影响我们自己的成本与成功率：
//
//	  · 豆包官网是主力线路，优先用；
//	  · 豆包提交失败（且**确定未被受理**）时，controller 兜底再试一次 m1；
//	  · 豆包线路出问题或需要压成本时，运营可以把这个开关关掉 ——
//	    中间件直接把执行模型改成 m1，豆包一个请求都不发。
//
// ⚠️ 为什么用三态指针而不是 bool：旧的生产 option JSON 里没有这个字段。
// bool 的零值 false 会被读成「豆包已关闭」，升级当天全站 seedance-2.0fast
// 静默改走 m1（客户无感，但豆包线路白白闲置，且与「默认优先豆包」的口径相反）。
// 指针零值 nil = 默认开。
package seedanceroute_setting

const (
	// Seedance20FastDoubaoModel 是对客公开名（客户请求里写的那个）。
	//
	// 2026-12-22 由 `seedance-2-0-fast` 改名，旧名立即停用：改名同时换了商品口径
	// （4–15 秒、只卖 480p/720p）与价目，旧名不能当兼容别名放行。
	Seedance20FastDoubaoModel = "seedance-2.0fast"

	// Seedance20StdDoubaoModel 是豆包 2.0 标准版的对外公开名（同一设计）：
	// 豆包官网标准版优先，失败兜底 seedance-2.0-m1（MegaAI ch33）。
	// 2026-12-22 起也支持 480p（¥0.13/秒）、720p（¥0.25/秒）。
	Seedance20StdDoubaoModel = "seedance-2-0"

	// Seedance20StdM1FallbackModel 是标准版的兜底执行模型（MegaAI ch33）。
	// 与 megabyai.Seedance20M1Model 必须同值（单测锁定）。
	Seedance20StdM1FallbackModel = "seedance-2.0-m1"

	// Seedance20FastM1FallbackModel 是豆包失败时的兜底执行模型（MegaAI ch33）。
	//
	// ⚠️ 与 relay/channel/task/megabyai 的 Seedance20FastM1Model 必须同值：
	// 两个包互相不依赖（setting 不能 import relay），这里只能重复一个字符串，
	// 改动时两处一起改（单测 TestSeedance20FastFallbackModelMatchesMegabyai 锁定）。
	Seedance20FastM1FallbackModel = "seedance-2.0-fast-m1"
)

// IsSeedance20FastDoubaoPreferred 判断「seedance-2.0fast 是否优先走豆包官网」。
//
// ⚠️ 刻意不看 Policy.Enabled（促销族规则总开关）：本开关管的是**另一个商品**的
// 供货选择，与 seedance2.5 促销族的成本调度无关，互相连坐只会制造
// 「按钮亮着、实际没生效」的静默故障（与 wan3 官网换货开关同一口径）。
func IsSeedance20FastDoubaoPreferred() bool {
	mu.RLock()
	defer mu.RUnlock()
	if current.Seedance20FastDoubaoEnabled == nil {
		return true
	}
	return *current.Seedance20FastDoubaoEnabled
}

// IsSeedance20StdDoubaoPreferred 判断「seedance-2-0（2.0 标准版）是否优先走豆包官网」。
//
// 与 fast 档那个开关**互相独立**：两档成本不同，停一条不该连坐另一条。
func IsSeedance20StdDoubaoPreferred() bool {
	mu.RLock()
	defer mu.RUnlock()
	if current.Seedance20StdDoubaoEnabled == nil {
		return true
	}
	return *current.Seedance20StdDoubaoEnabled
}

// WithSeedance20StdDoubaoEnabled 返回「把标准版豆包优先开关设成 enabled」的策略副本。
func WithSeedance20StdDoubaoEnabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.Seedance20StdDoubaoEnabled = &enabled
	out.UpdatedAt = nowUnix()
	return out
}

// ApplySeedance20StdDoubaoEnabled 把标准版开关设到**给定策略**上（批量改字段时用）。
func ApplySeedance20StdDoubaoEnabled(p Policy, enabled bool) Policy {
	out := clonePolicy(p)
	out.Seedance20StdDoubaoEnabled = &enabled
	out.UpdatedAt = nowUnix()
	return out
}

// WithSeedance20FastDoubaoEnabled 返回「把豆包优先开关设成 enabled」的策略副本。
//
// 纯函数，**不落库** —— 落库由调用方用 model.UpdateOption(OptionKey, json) 完成，
// 与 WithDoubaoFastShortEnabled / WithWan3GuanwangTjEnabled 同一套做法。
func WithSeedance20FastDoubaoEnabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.Seedance20FastDoubaoEnabled = &enabled
	out.UpdatedAt = nowUnix()
	return out
}

// ApplySeedance20FastDoubaoEnabled 把开关设到**给定策略**上（批量改字段时用）。
func ApplySeedance20FastDoubaoEnabled(p Policy, enabled bool) Policy {
	out := clonePolicy(p)
	out.Seedance20FastDoubaoEnabled = &enabled
	out.UpdatedAt = nowUnix()
	return out
}
