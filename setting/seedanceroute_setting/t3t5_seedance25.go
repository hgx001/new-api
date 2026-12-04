// Package seedanceroute_setting 的「MegaAI T3/T5 → seedance-2-5」手动改派开关。
//
// 背景（2026-12-04 用户口径）：MegaAI 渠道（ch33）上挂着两个同源商品：
//
//	T3-seedance-2.5   对外模型（客户请求里写的那个）
//	T5-seedance-2.5   对外模型（客户请求里写的那个）
//	seedance-2-5      改派目标（漫屋 ch20 执行）
//
// 两个源模型按次计价（ModelPrice 的 quota_type=1），客户请求哪个名字就按哪个
// 名字的价格收 —— 改派只是内部换货源，**不改变对客账单**。
//
// 开关语义（与「万相官网 → 客美 tj」那类手动换货开关同款）：
//
//	打开 = T3/T5 的请求改派 seedance-2-5；
//	关闭 = 完全不介入，请求留在 MegaAI 渠道。
//
// ⚠️ 与其它开关**不互斥**：这是另一个商品（MegaAI 的 T3/T5），
// 与促销族、万相族的手动换货开关可以任意同时打开。
// ⚠️ 也刻意不看 Policy.Enabled：不同商品的开关不互相连坐。
package seedanceroute_setting

import "strings"

// MegaAIT3Model 是 MegaAI 渠道 33 上的第一个源模型（对客名）。
const MegaAIT3Model = "T3-seedance-2.5"

// MegaAIT5Model 是 MegaAI 渠道 33 上的第二个源模型（对客名）。
const MegaAIT5Model = "T5-seedance-2.5"

// T3T5TargetModel 是改派的**目标模型**（漫屋 ch20 的对外名）。
//
// 刻意写成常量而不是给前端配置：这条链路的目标是固定货源，
// 配错一个字符就会把请求打到不存在的模型上（所有请求静默 404）。
const T3T5TargetModel = "seedance-2-5"

// T3T5SourceModels 返回本开关覆盖的源模型（**副本**，调用方随便改）。
//
// 顺序固定为 T3、T5，管理端状态快照与前端卡片都按这个顺序展示。
func T3T5SourceModels() []string {
	return []string{MegaAIT3Model, MegaAIT5Model}
}

// IsT3T5SourceModel 判断模型名是否属于本开关的源模型集合。
//
// 只认 T3/T5 两个精确名字：MegaAI 渠道上还有别的 seedance 变体，
// 用前缀/包含匹配会把没打算改派的商品一起换掉。
func IsT3T5SourceModel(modelName string) bool {
	switch strings.TrimSpace(modelName) {
	case MegaAIT3Model, MegaAIT5Model:
		return true
	default:
		return false
	}
}

// IsT3T5Seedance25Enabled 判断「T3/T5 → seedance-2-5」改派开关是否开启。
func IsT3T5Seedance25Enabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.T3T5Seedance25Enabled
}

// WithT3T5Seedance25Enabled 返回「把开关设成 enabled」的策略副本。
//
// 纯函数，**不落库** —— 落库由调用方用 model.UpdateOption 完成。
//
// 只改本字段：这是另一个商品，不需要（也不允许）连带改别的开关。
func WithT3T5Seedance25Enabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.T3T5Seedance25Enabled = enabled
	out.UpdatedAt = nowUnix()
	return out
}
