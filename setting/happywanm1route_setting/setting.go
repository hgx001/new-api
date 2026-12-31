// Package happywanm1route_setting 保存「happywan / happywan-prime 主力走
// MegaAI m1」的开关与熔断参数（2026-12-31）。
//
// 与 happywanroute_setting 的分工：
//   - 那个包管有赞成本分流（happywan → happywan-orbi / z-happywan-prime）；
//   - 这里管 MegaAI 主力路由（happywan → happywan-m1 / happywan-prime-m1）
//     及其失败兜底（m1 确定性未受理 → 常驻 happywan / happywan-prime 重提）。
//
// 两套熔断状态完全独立，不共用 options key，也不共用 Pairs 映射，避免
// SourceFor 在同一源模型上出现二义性。
package happywanm1route_setting

import (
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// OptionKey 是这份配置在 options 表里的键名。
const OptionKey = "HappyWanM1RoutePolicy"

// 主力路由与常驻模型配对。
const (
	SourceHappyWan        = "happywan"
	SourceHappyWanPrime   = "happywan-prime"
	TargetHappyWanM1      = "happywan-m1"
	TargetHappyWanPrimeM1 = "happywan-prime-m1"
)

// 熔断默认值：10 分钟窗口内累计 2 次「兜底成功」→ 暂停 m1 主力 10 分钟。
//
// 计数信号是「兜底成功」而不是「提交失败」：m1 拒掉的请求如果在常驻模型上
// 一次就过了，说明请求本身合法、确实是 m1 的问题；兜底也失败更像是客户参数
// 问题，不该据此熔断（会把好链路一起关掉）。
const (
	defaultFailureWindowSeconds = 600
	defaultFailureThreshold     = 2
	defaultOpenSeconds          = 600
)

// Policy 是可通过 options 表下发的配置部分。
type Policy struct {
	// Enabled 总开关。false = 不改写 body，请求按原样走常驻模型。
	Enabled bool `json:"enabled"`
	// 0 表示用代码默认值（保证 options 里没有这几个字段时行为不变）。
	FailureWindowSeconds int64 `json:"failure_window_seconds"`
	FailureThreshold     int   `json:"failure_threshold"`
	OpenSeconds          int64 `json:"open_seconds"`
}

func defaultPolicy() Policy {
	return Policy{
		Enabled:              true,
		FailureWindowSeconds: defaultFailureWindowSeconds,
		FailureThreshold:     defaultFailureThreshold,
		OpenSeconds:          defaultOpenSeconds,
	}
}

type targetHealth struct {
	failures   []int64
	openUntil  int64
	openReason string
}

var (
	mu      sync.RWMutex
	current = defaultPolicy()
	health  = map[string]*targetHealth{}
)

// Get 返回当前配置的副本。
func Get() Policy {
	mu.RLock()
	defer mu.RUnlock()
	return current
}

// MarshalJSONString 把当前配置序列化成 JSON（写回 option 用）。
func MarshalJSONString() string {
	mu.RLock()
	defer mu.RUnlock()
	encoded, err := common.Marshal(current)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// UpdateFromJSONString 用管理员提交的 JSON 覆盖配置。
//
// 只覆盖配置：熔断状态（health）是运行时观测值，编辑配置不会清空它 ——
// 否则「改一次开关」就等于把「m1 正在拒单」这条事实抹掉。
func UpdateFromJSONString(jsonStr string) error {
	var parsed Policy
	if err := common.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if parsed.FailureWindowSeconds <= 0 {
		parsed.FailureWindowSeconds = defaultFailureWindowSeconds
	}
	if parsed.FailureThreshold <= 0 {
		parsed.FailureThreshold = defaultFailureThreshold
	}
	if parsed.OpenSeconds <= 0 {
		parsed.OpenSeconds = defaultOpenSeconds
	}
	current = parsed
	return nil
}

func IsEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.Enabled
}

// BreakerOpen 判断目标 m1 模型当前是否处于熔断（true = 本轮不要改派）。
func BreakerOpen(targetModel string, now int64) (bool, int64, string) {
	mu.RLock()
	defer mu.RUnlock()
	state, ok := health[strings.TrimSpace(targetModel)]
	if !ok {
		return false, 0, ""
	}
	if state.openUntil > now {
		return true, state.openUntil, state.openReason
	}
	return false, 0, ""
}

// RecordFallbackSuccess 记录一次「m1 拒单、常驻模型重提成功」。
// 达到阈值时打开熔断，返回 (是否刚刚打开, 截止时间)。
func RecordFallbackSuccess(targetModel string, now int64, reason string) (bool, int64) {
	trimmed := strings.TrimSpace(targetModel)
	if trimmed == "" {
		return false, 0
	}
	mu.Lock()
	defer mu.Unlock()
	state := healthFor(trimmed)
	cutoff := now - current.FailureWindowSeconds
	kept := state.failures[:0]
	for _, at := range state.failures {
		if at >= cutoff {
			kept = append(kept, at)
		}
	}
	kept = append(kept, now)
	state.failures = kept
	if int64(len(kept)) < int64(current.FailureThreshold) {
		return false, 0
	}
	// 阈值命中：清空计数并打开熔断，避免「到期后半开第一秒就再次被同一批旧计数打满」。
	state.failures = nil
	state.openUntil = now + current.OpenSeconds
	state.openReason = strings.TrimSpace(reason)
	if state.openReason == "" {
		state.openReason = "m1 近期拒单"
	}
	return true, state.openUntil
}

// ResetBreaker 手动清除某个目标的熔断（运维 / 测试用）。
func ResetBreaker(targetModel string) {
	mu.Lock()
	defer mu.Unlock()
	delete(health, strings.TrimSpace(targetModel))
}

// healthFor 取（必要时创建）某目标的运行状态。调用方必须已持写锁。
func healthFor(target string) *targetHealth {
	state, ok := health[target]
	if !ok {
		state = &targetHealth{}
		health[target] = state
	}
	return state
}
