// Package happywanroute_setting 保存「happywan / happywan-prime 优先分流到
// happywan-orbi / z-happywan-prime」的开关、配对与熔断参数（2026-12-18）。
//
// 为什么要这个包：分流是**成本优化**（orbi 与 z-prime 的上游秒价更低），
// 但它会改变「客户请求的模型名」到「上游真正执行的模型」，所以必须满足两条：
//
//  1. 计费原点不变：账单 / 任务列表 / 广场仍按客户请求的旧模型名与旧价格
//     （改写只写 RouteOriginModel，见 middleware/happywan_orbi_route.go）；
//  2. 一旦便宜模型被证明不可用，要能立刻「整体退回常驻模型」——
//     既包括运营手动关开关，也包括自动熔断（这里的内存状态）。
//
// 与 seedanceroute_setting 的分工：那个包管促销族 / 万相族的条件路由；
// 这里只管 happywan 这一族的「成本分流」，互不读取。
package happywanroute_setting

import (
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// OptionKey 是这份配置在 options 表里的键名。
const OptionKey = "HappyWanRoutePolicy"

// 默认配对：客户请求的旧模型 → 更便宜的新模型。
//
// ⚠️ 两对都是「独立商品」不是别名：上游两套成本、两套售价，只在**内部调度**
// 时互换。对客模型名、价格、广场卡片一个字都不能变。
const (
	SourceHappyWan       = "happywan"
	SourceHappyWanPrime  = "happywan-prime"
	TargetHappyWanOrbi   = "happywan-orbi"
	TargetZHappyWanPrime = "z-happywan-prime"
)

// 熔断默认值（2026-12-18 口径）：
//
//	10 分钟窗口内累计 2 次「兜底成功」→ 判为目标模型不可用，暂停分流 10 分钟。
//
// 为什么计数信号是「兜底成功」而不是「提交失败」：便宜模型拒掉的请求如果
// 在常驻模型上一次就过了，说明请求本身合法、确实是便宜模型的问题；
// 如果兜底也失败，更像是客户参数问题，不该据此熔断（会把好链路一起关掉）。
const (
	defaultFailureWindowSeconds = 600
	defaultFailureThreshold     = 2
	defaultOpenSeconds          = 600
)

// Policy 是可通过 options 表下发的配置部分。
type Policy struct {
	// Enabled 总开关。false = 完全不分流（请求按原样走常驻模型）。
	Enabled bool `json:"enabled"`
	// Pairs 是「源模型 → 目标模型」。键与值都是**对外公开模型名**。
	// 配置里删掉某一对 = 只关这一对的分流。
	Pairs map[string]string `json:"pairs"`
	// FailureWindowSeconds / FailureThreshold / OpenSeconds 熔断参数。
	// 0 表示用代码里的默认值（保证「options 里没有这几个字段」时行为不变）。
	FailureWindowSeconds int64 `json:"failure_window_seconds"`
	FailureThreshold     int   `json:"failure_threshold"`
	OpenSeconds          int64 `json:"open_seconds"`
}

func defaultPolicy() Policy {
	return Policy{
		// Enabled 默认**关闭**：这是「换上游模型」级别的变更，第一次上线要先
		// 看日志确认会分流哪些请求，再由运维在 options 里写
		// {"enabled":true,...} 打开。默认开着等于「发版即改生产交付」。
		Enabled: false,
		Pairs: map[string]string{
			SourceHappyWan:      TargetHappyWanOrbi,
			SourceHappyWanPrime: TargetZHappyWanPrime,
		},
		FailureWindowSeconds: defaultFailureWindowSeconds,
		FailureThreshold:     defaultFailureThreshold,
		OpenSeconds:          defaultOpenSeconds,
	}
}

// targetHealth 是**进程内**的熔断状态（不落库）。
//
// 不落库的理由：它表达的是「这个实例最近观察到便宜模型在拒单」，
// 属于运行时观测值而不是配置；落库会让每次失败都要写一次 option，
// 而重启后从零开始本来也合理（第一个请求就会重新验证）。
type targetHealth struct {
	// failures 是窗口内「兜底成功」的时间戳（Unix 秒）。
	failures []int64
	// openUntil > now 表示熔断生效；openReason 供日志用。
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
	out := current
	out.Pairs = make(map[string]string, len(current.Pairs))
	for source, target := range current.Pairs {
		out.Pairs[source] = target
	}
	return out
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
// 只覆盖**配置**：熔断状态（health）是运行时观测值，编辑配置不会清空它 ——
// 否则「改一次开关」就等于把「便宜模型正在拒单」这条事实抹掉。
func UpdateFromJSONString(jsonStr string) error {
	var parsed Policy
	if err := common.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if parsed.Pairs == nil {
		parsed.Pairs = current.Pairs
	}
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

// IsEnabled 判断总开关。
func IsEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.Enabled
}

// TargetFor 返回「源模型本次应分流到的目标模型」。
//
// 第二个返回值为 false 表示：总开关关闭、或这一对没配（= 不分流）。
func TargetFor(sourceModel string) (string, bool) {
	trimmed := strings.TrimSpace(sourceModel)
	if trimmed == "" {
		return "", false
	}
	mu.RLock()
	defer mu.RUnlock()
	if !current.Enabled {
		return "", false
	}
	target, ok := current.Pairs[trimmed]
	if !ok {
		return "", false
	}
	target = strings.TrimSpace(target)
	if target == "" || target == trimmed {
		return "", false
	}
	return target, true
}

// SourceFor 反向查询：目标模型对应哪个源模型（兜底重试与日志用）。
func SourceFor(targetModel string) (string, bool) {
	trimmed := strings.TrimSpace(targetModel)
	if trimmed == "" {
		return "", false
	}
	mu.RLock()
	defer mu.RUnlock()
	for source, target := range current.Pairs {
		if strings.TrimSpace(target) == trimmed {
			return source, true
		}
	}
	return "", false
}

// BreakerOpen 判断目标模型当前是否处于熔断（true = 本轮不要分流）。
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

// RecordFallbackSuccess 记录一次「便宜模型拒单、常驻模型重提成功」。
//
// 这是熔断的**唯一**计数信号（见文件头的说明）。达到阈值时打开熔断，
// 返回 (是否刚刚打开, 截止时间)。
func RecordFallbackSuccess(targetModel string, now int64, reason string) (bool, int64) {
	trimmed := strings.TrimSpace(targetModel)
	if trimmed == "" {
		return false, 0
	}
	mu.Lock()
	defer mu.Unlock()
	state := healthFor(trimmed)
	window := current.FailureWindowSeconds
	cutoff := now - window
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
		state.openReason = "便宜模型近期拒单"
	}
	return true, state.openUntil
}

// ResetBreaker 手动清除某个目标的熔断（运维接口 / 测试用）。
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
