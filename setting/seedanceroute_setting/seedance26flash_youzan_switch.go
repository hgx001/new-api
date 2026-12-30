package seedanceroute_setting

import "strings"

const (
	// Seedance26FlashTargetOptionDefault 是「有赞优先」开关的默认主目标（有赞 ch17）。
	Seedance26FlashTargetOptionDefault = Seedance26FlashYouzanPrimaryModel
)

// Seedance26FlashRouteTargets 是「seedance-2.6-flash 供货方」开关允许的目标白名单：
// 有赞主力、有赞 720P 特惠兜底、MegaAI m1（等同于关掉有赞）。
func Seedance26FlashRouteTargets() []string {
	return []string{
		Seedance26FlashYouzanPrimaryModel,
		Seedance26FlashYouzanPromoModel,
		Seedance26FlashM1Model,
	}
}

// NormalizeSeedance26FlashTarget 归一目标名；不在白名单里返回空串。
func NormalizeSeedance26FlashTarget(raw string) string {
	trimmed := strings.TrimSpace(raw)
	for _, allowed := range Seedance26FlashRouteTargets() {
		if trimmed == allowed {
			return trimmed
		}
	}
	return ""
}

// IsSeedance26FlashYouzanPreferred 判断「seedance-2.6-flash 是否优先走有赞」。
//
// 刻意不看 Policy.Enabled（促销族规则总开关）：本开关管的是另一个商品的供货选择，
// 与 seedance2.5 促销族的成本调度无关，互相连坐只会制造「按钮亮着、实际没生效」的静默故障。
// 三态指针 nil = 默认开，保证旧配置升级当天行为逐字节不变。
func IsSeedance26FlashYouzanPreferred() bool {
	mu.RLock()
	defer mu.RUnlock()
	if current.Seedance26FlashYouzanEnabled == nil {
		return true
	}
	return *current.Seedance26FlashYouzanEnabled && current.Seedance26FlashYouzanTarget != Seedance26FlashM1Model
}

// Seedance26FlashYouzanTargetModel 返回当前配置的 720P/1080P 主目标（归一后）。
func Seedance26FlashYouzanTargetModel() string {
	mu.RLock()
	defer mu.RUnlock()
	if normalized := NormalizeSeedance26FlashTarget(current.Seedance26FlashYouzanTarget); normalized != "" {
		return normalized
	}
	return Seedance26FlashTargetOptionDefault
}

// ResolveSeedance26FlashTarget 返回本次请求 720P/1080P 应改派到的目标；
// 空串 = 不改派（留在 MegaAI m1）。
func ResolveSeedance26FlashTarget() string {
	if !IsSeedance26FlashYouzanPreferred() {
		return ""
	}
	target := Seedance26FlashYouzanTargetModel()
	if target == Seedance26FlashM1Model {
		return ""
	}
	return target
}

// WithSeedance26FlashYouzanRoute 返回「把有赞开关与目标设成给定值」的策略副本（不落库）。
func WithSeedance26FlashYouzanRoute(enabled bool, target string) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	normalized := NormalizeSeedance26FlashTarget(target)
	out.Seedance26FlashYouzanTarget = normalized
	enabledPtr := enabled && normalized != "" && normalized != Seedance26FlashM1Model
	out.Seedance26FlashYouzanEnabled = &enabledPtr
	out.UpdatedAt = nowUnix()
	return out
}

// ApplySeedance26FlashYouzanRoute 把开关与目标设到给定策略上（批量改字段时用）。
func ApplySeedance26FlashYouzanRoute(p Policy, enabled bool, target string) Policy {
	out := clonePolicy(p)
	normalized := NormalizeSeedance26FlashTarget(target)
	out.Seedance26FlashYouzanTarget = normalized
	enabledPtr := enabled && normalized != "" && normalized != Seedance26FlashM1Model
	out.Seedance26FlashYouzanEnabled = &enabledPtr
	out.UpdatedAt = nowUnix()
	return out
}
