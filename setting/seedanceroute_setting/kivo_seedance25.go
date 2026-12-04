// Package seedanceroute_setting 的「seedance-2.5-kivo → seedance-2-5」手动改派开关。
//
// 背景（2026-12-04 用户口径）：有赞 Wan3 渠道（ch17，type 63）上挂着两个同源商品：
//
//	seedance-2.5-kivo   对外模型（客户请求里写的那个，本开关的源）
//	seedance2.5-特惠     促销族母本（另一条规则管，与本开关无关）
//	seedance-2-5         改派目标（漫屋 ch20 执行）
//
// kivo 与「seedance2.5-特惠」同渠道、同上游契约、同为 ModelPrice 按次计价
// （quota_type=1）：客户请求哪个名字就按哪个名字的价格收，改派只是内部换货源，
// **不改变对客账单**。
//
// 开关语义（与 T3/T5、万相那类手动换货开关同款）：
//
//	打开 = seedance-2.5-kivo 的请求改派 seedance-2-5；
//	关闭 = 完全不介入，请求留在有赞渠道。
//
// ⚠️ 与 T3/T5 开关**不互斥、不连坐**：两者只是碰巧共用一个改派目标，
// 源商品、源渠道、经营判断都不同；With 构造函数只改本字段。
// ⚠️ 也刻意不看 Policy.Enabled（促销族规则总开关）：不同商品不互相连坐。
package seedanceroute_setting

import "strings"

// KivoSeedance25Model 是改派的**源模型**（对外名，客户请求里写的那个）。
//
// 只认这一个精确名字：有赞渠道上还挂着 seedance2.5-特惠 等促销族商品，
// 用前缀/包含匹配会把促销族流量一起换走（它的计费口径由另一套规则决定）。
const KivoSeedance25Model = "seedance-2.5-kivo"

// KivoSeedance25TargetModel 是改派的**目标模型**（漫屋 ch20 的对外名）。
//
// 与 T3/T5 开关的目标是**同一条货源**，所以刻意复用同一个常量：
// 各写一份字面量迟早会漂（一处改了另一处忘改 = 请求打到不存在的模型上静默全 404）。
const KivoSeedance25TargetModel = T3T5TargetModel

// KivoSeedance25SourceModels 返回本开关覆盖的源模型（**副本**，调用方随便改）。
func KivoSeedance25SourceModels() []string {
	return []string{KivoSeedance25Model}
}

// IsKivoSeedance25SourceModel 判断模型名是否属于本开关的源模型集合。
func IsKivoSeedance25SourceModel(modelName string) bool {
	return strings.TrimSpace(modelName) == KivoSeedance25Model
}

// IsKivoSeedance25Enabled 判断「kivo → seedance-2-5」改派开关是否开启。
//
// ⚠️ 与 IsT3T5Seedance25Enabled 完全独立：两个开关各管各的源模型。
func IsKivoSeedance25Enabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.Seedance25KivoEnabled
}

// WithKivoSeedance25Enabled 返回「把开关设成 enabled」的策略副本。
//
// 纯函数，**不落库** —— 落库由调用方用 model.UpdateOption 完成。
//
// 只改本字段：这是另一个商品，不需要（也不允许）连带改 T3/T5、豆包闸门等开关。
func WithKivoSeedance25Enabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.Seedance25KivoEnabled = enabled
	out.UpdatedAt = nowUnix()
	return out
}
