// Package seedanceroute_setting 的「MegaAI T3/T5 → seedance-2-5」手动改派开关。
//
// 背景（2026-12-04 用户口径）：MegaAI 渠道（老机 ch33 / 新机 ch34）上挂着几个同源商品：
//
//	T3-seedance-2.5-flash  对外模型（客户请求里写的那个，本开关的源）
//	T5-seedance-2.5        对外模型（客户请求里写的那个，与本开关共用同一颗按钮）
//	seedance-2-5           改派目标（漫屋 ch20 执行）
//
// 两个源模型按次计价（ModelPrice 的 quota_type=1），客户请求哪个名字就按哪个
// 名字的价格收 —— 改派只是内部换货源，**不改变对客账单**。
//
// 开关语义（与「万相官网 → 客美 tj」那类手动换货开关同款）：
//
//	打开 = T3-flash / T5 的请求（命中下面两个条件时）改派 seedance-2-5；
//	关闭 = 完全不介入，请求留在 MegaAI 渠道。
//
// ⚠️ 与其它开关**不互斥**：这是另一个商品（MegaAI 的 T3-flash / T5），
// 与促销族、万相族的手动换货开关可以任意同时打开。
// ⚠️ 也刻意不看 Policy.Enabled：不同商品的开关不互相连坐。
//
// ⚠️ 2026-12-06 口径变更：**T3 母本（T3-seedance-2.5）移出本开关的源集合**。
// 用户明确「只接 T3-seedance-2.5-flash」；而且母本在老机既没有 abilities
// 也没有渠道（请求本来就是 503），改派它等于把「无渠道」变成「改派成功」，
// 让一个已经下线的商品悄悄复活。真要接母本，先补渠道再改这里。
package seedanceroute_setting

import (
	"strings"
	"time"
)

// MegaAIT3FlashModel 是 MegaAI 渠道上的 T3 源模型（对客名）。
//
// 只认这个精确名字：MegaAI 渠道上还挂着 T1 / T5 / 母本等变体，
// 用前缀/包含匹配会把没打算改派的商品一起换掉。
const MegaAIT3FlashModel = "T3-seedance-2.5-flash"

// MegaAIT3ParentModel 是 T3 母本名，**刻意不在**本开关的源模型集合里。
//
// 保留这个常量只为两件事：文档/日志里能指名道姓地说明「它不归这颗按钮管」，
// 以及将来若母本补了渠道、要重新纳入时，不用再从字符串里翻名字。
const MegaAIT3ParentModel = "T3-seedance-2.5"

// MegaAIT5Model 是 MegaAI 渠道上的第二个源模型（对客名）。
const MegaAIT5Model = "T5-seedance-2.5"

// T3T5TargetModel 是改派的**目标模型**（漫屋 ch20 的对外名）。
//
// 刻意写成常量而不是给前端配置：这条链路的目标是固定货源，
// 配错一个字符就会把请求打到不存在的模型上（所有请求静默 404）。
const T3T5TargetModel = "seedance-2-5"

// T3T5SourceModels 返回本开关覆盖的源模型（**副本**，调用方随便改）。
//
// 顺序固定为 T3-flash、T5，管理端状态快照与前端卡片都按这个顺序展示。
func T3T5SourceModels() []string {
	return []string{MegaAIT3FlashModel, MegaAIT5Model}
}

// IsT3T5SourceModel 判断模型名是否属于本开关的源模型集合。
//
// 只认 T3-flash / T5 两个精确名字（母本不在集合里，见包头注释）。
func IsT3T5SourceModel(modelName string) bool {
	switch strings.TrimSpace(modelName) {
	case MegaAIT3FlashModel, MegaAIT5Model:
		return true
	default:
		return false
	}
}

// IsT3T5Seedance25Enabled 判断「T3-flash / T5 → seedance-2-5」改派开关是否开启。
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
//
// ⚠️ 写入口（controller）用的是 MergeT3T5Seedance25Enabled：一次请求可能
// 同时改开关与三个条件，从全局克隆的 With 版本会让后改的字段吃掉先改的。
// 这里保留 With 只为「只拨开关」的老路径与单测兼容。
func WithT3T5Seedance25Enabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.T3T5Seedance25Enabled = enabled
	out.UpdatedAt = nowUnix()
	return out
}

// ── 每日改派配额与时长窗口（2026-12-06 用户需求）────────────────────────
//
// 用户原话：「我想把 t3 和 seedance-2.5-kivo 都路由到豆包的模型，并且可以选择
// 条件」——kivo 那一路的条件在 2026-12-04 已经做过（kivo_seedance25.go），
// 这一组是**同一套语义**在 T3-flash / T5 上的落地。
//
// 与 kivo 的配额**各自独立**：kivo 是有赞的按秒商品，T3-flash/T5 是 MegaAI 的
// 按次商品，运营按「条数/时长」调节的是两条不同的成本曲线。
// 共用一个计数器会让两边互相偷额度，运营永远对不上账。

// T3T5Seedance25QuotaDayKey 返回 now 所属配额周期的日期键（北京时间，2 点分界）。
//
// 分界线语义与 kivo 完全一致：2 点之前算**前一天**（那还是上一周期的尾巴），
// 2 点及之后算当天。取 2 点是因为豆包自己在北京时间凌晨 2 点重置额度 ——
// 两边必须同一周期，否则「运营看到今天还没满」而豆包额度已经用光。
func T3T5Seedance25QuotaDayKey(nowUnix int64) string {
	local := time.Unix(nowUnix, 0).In(beijingZone)
	if local.Hour() < kivoQuotaResetHour {
		local = local.AddDate(0, 0, -1)
	}
	return local.Format("2006-01-02")
}

// T3T5Seedance25RoutedToday 返回**当前周期**已改派的条数。
//
// 跨周期时按 0 返回，且**不写库**：读路径不产生副作用 —— 一次 GET 状态
// 不该改 options 表；过期计数会在下一次真正改派时被覆盖。
func T3T5Seedance25RoutedToday(now int64) int {
	mu.RLock()
	defer mu.RUnlock()
	return t3t5RoutedInCycle(current, now)
}

func t3t5RoutedInCycle(p Policy, nowUnix int64) int {
	if p.T3T5Seedance25CountDay != T3T5Seedance25QuotaDayKey(nowUnix) {
		return 0
	}
	if p.T3T5Seedance25RoutedCount < 0 {
		return 0
	}
	return p.T3T5Seedance25RoutedCount
}

// T3T5Seedance25QuotaExhausted 判断「本周期配额是否已用完」。
//
// 上限 0 = 不限，永远返回 false（默认状态，行为与加配额前一致）。
func T3T5Seedance25QuotaExhausted(now int64) bool {
	mu.RLock()
	defer mu.RUnlock()
	return t3t5QuotaExhausted(current, now)
}

func t3t5QuotaExhausted(p Policy, nowUnix int64) bool {
	if p.T3T5Seedance25MaxPerDay <= 0 {
		return false
	}
	return t3t5RoutedInCycle(p, nowUnix) >= p.T3T5Seedance25MaxPerDay
}

// T3T5Seedance25QuotaRemaining 返回本周期还能改派几条。
//
// 0 有两种含义：「不限」（没配上限）与「已用完」—— 需要区分时用配额上限
// 与 QuotaExhausted 判断。
func T3T5Seedance25QuotaRemaining(now int64) int {
	mu.RLock()
	defer mu.RUnlock()
	if current.T3T5Seedance25MaxPerDay <= 0 {
		return 0
	}
	remaining := current.T3T5Seedance25MaxPerDay - t3t5RoutedInCycle(current, now)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// T3T5Seedance25SecondsAllowed 判断某个时长是否落在改派窗口内。
//
// 闭区间语义：min <= seconds <= max，0 表示该侧不限。
// 与 kivo 共用 secondsWithinKivoWindow 那一份实现（那边已经处理了
// 「min > max 的脏配置一律全挡」）。
func T3T5Seedance25SecondsAllowed(seconds int) bool {
	mu.RLock()
	minSeconds := current.T3T5Seedance25MinSeconds
	maxSeconds := current.T3T5Seedance25MaxSeconds
	mu.RUnlock()

	return secondsWithinKivoWindow(minSeconds, maxSeconds, seconds)
}

// T3T5Seedance25MaxPerDay / MinSeconds / MaxSeconds 是三个配置项的读取器。
func T3T5Seedance25MaxPerDay() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.T3T5Seedance25MaxPerDay
}

func T3T5Seedance25MinSeconds() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.T3T5Seedance25MinSeconds
}

func T3T5Seedance25MaxSeconds() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.T3T5Seedance25MaxSeconds
}

// ── Merge* 系列：在**已有副本**上改字段（纯函数）────────────────────────
//
// 与 kivo 同款理由：写入口一次请求可能同时改开关 + 三个配置项。
// 每个 With 构造都从「全局当前值」克隆，连续调用会互相覆盖
// （先 With 开关、再 With 上限 —— 上限那份是从旧全局克隆的，开关改动丢失）。
// Merge 系列只改自己那个字段，其余原样保留，调用方链起来即可。

// MergeT3T5Seedance25Enabled 在 base 上设置开关（纯函数）。
func MergeT3T5Seedance25Enabled(base Policy, enabled bool) Policy {
	base.T3T5Seedance25Enabled = enabled
	base.UpdatedAt = nowUnix()
	return base
}

// MergeT3T5MaxPerDay 在 base 上设置每日上限（负数归一成 0 = 不限）。
func MergeT3T5MaxPerDay(base Policy, maxPerDay int) Policy {
	if maxPerDay < 0 {
		maxPerDay = 0
	}
	base.T3T5Seedance25MaxPerDay = maxPerDay
	base.UpdatedAt = nowUnix()
	return base
}

// MergeT3T5SecondsWindow 在 base 上设置时长窗口（纯函数）。
//
// 只改传进来的那一侧：nil 表示「这次不动它」—— 卡片上两个输入框可以分开保存。
// 合并后若 min > max（两侧都 > 0）返回 ok=false，由调用方拒绝落库，
// 且返回**原始 base**（不能交回一份「已经写坏、只是被标了 false」的策略）。
func MergeT3T5SecondsWindow(base Policy, minSeconds, maxSeconds *int) (Policy, bool) {
	out := base
	if minSeconds != nil {
		value := *minSeconds
		if value < 0 {
			value = 0
		}
		out.T3T5Seedance25MinSeconds = value
	}
	if maxSeconds != nil {
		value := *maxSeconds
		if value < 0 {
			value = 0
		}
		out.T3T5Seedance25MaxSeconds = value
	}
	if out.T3T5Seedance25MinSeconds > 0 && out.T3T5Seedance25MaxSeconds > 0 &&
		out.T3T5Seedance25MinSeconds > out.T3T5Seedance25MaxSeconds {
		return base, false
	}
	out.UpdatedAt = nowUnix()
	return out, true
}

// WithT3T5Seedance25RoutedIncrement 返回「把本周期计数 +1」的策略副本（纯函数）。
//
// 跨周期时从 1 重新开始（旧计数自动作废，不需要额外的清零任务）。
//
// ⚠️ 封顶只是让**计数器**不出现 16/15 这种脏值，它挡不住并发多送的单 ——
// 与 kivo 同一套取舍：判定在 middleware（读计数）、计数在这里（受理成功后才 +1），
// 中间没有原子占位，同一瞬间的并发请求会一起读到「还没满」。超发上界 = 那一刻
// 的并发数；接受这个上界，是为了不让校验失败/被上游拒的单白扣运营额度。
// 2026-12-06 审查确认：不存在「改派前原子占位」函数（旧注释曾这么写，是错的）。
func WithT3T5Seedance25RoutedIncrement(now int64) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()

	next := t3t5RoutedInCycle(out, now) + 1
	if out.T3T5Seedance25MaxPerDay > 0 && next > out.T3T5Seedance25MaxPerDay {
		next = out.T3T5Seedance25MaxPerDay
	}
	out.T3T5Seedance25RoutedCount = next
	out.T3T5Seedance25CountDay = T3T5Seedance25QuotaDayKey(now)
	out.UpdatedAt = nowUnix()
	return out
}

// MergeT3T5QuotaReset 在 base 上把本周期计数归零（纯函数）。
//
// 用途：运营手动打开开关 = 「我又给了一批额度」。不归零的话，
// 昨天接满 N 条的开关今天点开也一单都送不出去（与豆包链路、kivo 同口径）。
func MergeT3T5QuotaReset(base Policy, now int64) Policy {
	base.T3T5Seedance25RoutedCount = 0
	base.T3T5Seedance25CountDay = T3T5Seedance25QuotaDayKey(now)
	base.UpdatedAt = nowUnix()
	return base
}
