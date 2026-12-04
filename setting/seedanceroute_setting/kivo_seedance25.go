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

import (
	"strings"
	"time"
)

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

// ── 每日改派配额与时长窗口（2026-12-04 用户需求）─────────────────────────
//
// 用户原话：「kivo 路由到豆包这个开关支持限制数量不，比如说我限制一天只能
// 路由 10 条到豆包，超过就直接关闭豆包渠道，走原路线，可以手动设置要路由
// 多少条；再加一个选择时长秒数的配置，我可以手动选择时长是多少的路由，
// 比如选择大于 20 秒的。」
//
// 这两件事都是**本开关自己的**约束，与豆包链路的接单额度（DoubaoLinkMaxTasks）
// 相互独立：那条管「促销族改派 + 班车」的总量，这条只数 kivo 一个商品。
// 共用一个计数器会让两边互相偷额度，运营永远对不上账。

// kivoQuotaResetHour 是配额滚动的小时（北京时间）。
//
// 取 2 而不是 0：这条配额管的是「往豆包送多少单」，而豆包自己在北京时间
// 凌晨 2 点重置额度（见 quotaResetHour 的长注释）。两边必须同一周期 ——
// 按午夜滚动会错位两小时：0-2 点用的是「新周期」配额，而上游额度还没换。
const kivoQuotaResetHour = quotaResetHour

// KivoSeedance25QuotaDayKey 返回 now 所属配额周期的日期键（北京时间，2 点分界）。
//
// 分界线语义：2 点之前算**前一天**（那还是上一周期的尾巴），2 点及之后算当天。
// 例：12-05 01:30 → "2026-12-04"；12-05 02:00 → "2026-12-05"。
func KivoSeedance25QuotaDayKey(nowUnix int64) string {
	local := time.Unix(nowUnix, 0).In(beijingZone)
	if local.Hour() < kivoQuotaResetHour {
		local = local.AddDate(0, 0, -1)
	}
	return local.Format("2006-01-02")
}

// KivoSeedance25RoutedToday 返回**当前周期**已改派的条数。
//
// 跨周期时按 0 返回，且**不写库**：读路径不产生副作用 —— 一次 GET 状态
// 不该改 options 表；过期计数会在下一次真正改派时被 With... 覆盖。
func KivoSeedance25RoutedToday(now int64) int {
	mu.RLock()
	defer mu.RUnlock()
	return kivoRoutedInCycle(current, now)
}

func kivoRoutedInCycle(p Policy, nowUnix int64) int {
	if p.Seedance25KivoCountDay != KivoSeedance25QuotaDayKey(nowUnix) {
		return 0
	}
	if p.Seedance25KivoRoutedCount < 0 {
		return 0
	}
	return p.Seedance25KivoRoutedCount
}

// KivoSeedance25QuotaExhausted 判断「本周期配额是否已用完」。
//
// 上限 0 = 不限，永远返回 false（默认状态，行为与加配额前一致）。
func KivoSeedance25QuotaExhausted(now int64) bool {
	mu.RLock()
	defer mu.RUnlock()
	return kivoQuotaExhausted(current, now)
}

func kivoQuotaExhausted(p Policy, nowUnix int64) bool {
	if p.Seedance25KivoMaxPerDay <= 0 {
		return false
	}
	return kivoRoutedInCycle(p, nowUnix) >= p.Seedance25KivoMaxPerDay
}

// KivoSeedance25QuotaRemaining 返回本周期还能改派几条。0 有两种含义：
// 「不限」（没配上限）与「已用完」—— 需要区分时用配额上限与 Exhausted 判断。
func KivoSeedance25QuotaRemaining(now int64) int {
	mu.RLock()
	defer mu.RUnlock()
	if current.Seedance25KivoMaxPerDay <= 0 {
		return 0
	}
	remaining := current.Seedance25KivoMaxPerDay - kivoRoutedInCycle(current, now)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// KivoSeedance25RoutingAllowed 判断「现在这条 kivo 请求该不该改派」。
//
// 三个条件：开关打开、配额没用完、豆包链路没被关。
//
// ⚠️ 时长窗口不在这里判：它需要请求的秒数，由中间件用
// KivoSeedance25SecondsAllowed 单独判（本函数是「与请求无关」的那部分）。
func KivoSeedance25RoutingAllowed(now int64) bool {
	if !IsKivoSeedance25Enabled() {
		return false
	}
	if kivoQuotaExhausted(Get(), now) {
		return false
	}
	return !IsDoubaoLinkOff()
}

// KivoSeedance25SecondsAllowed 判断某个时长是否落在改派窗口内。
//
// 闭区间语义：min <= seconds <= max。0 表示该侧不限。
// min > max（正常写不进去，但 option 可能被手改）时返回 false：
// 宁可全部不改派（走原链路，客户照常出片），也不要按一个说不清的窗口乱送。
func KivoSeedance25SecondsAllowed(seconds int) bool {
	mu.RLock()
	minSeconds := current.Seedance25KivoMinSeconds
	maxSeconds := current.Seedance25KivoMaxSeconds
	mu.RUnlock()

	if minSeconds > 0 && maxSeconds > 0 && minSeconds > maxSeconds {
		return false
	}
	if minSeconds > 0 && seconds < minSeconds {
		return false
	}
	if maxSeconds > 0 && seconds > maxSeconds {
		return false
	}
	return true
}

// WithKivoSeedance25Quota 返回「把每日上限设成 maxPerDay」的策略副本（纯函数）。
//
// 不改计数：改上限是配置动作，当前周期的已用条数继续有效 ——
// 把上限从 10 调到 3 时，已经送出去的 5 单不会凭空退回。
func WithKivoSeedance25Quota(maxPerDay int) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	if maxPerDay < 0 {
		maxPerDay = 0
	}
	out.Seedance25KivoMaxPerDay = maxPerDay
	out.UpdatedAt = nowUnix()
	return out
}

// WithKivoSeedance25SecondsWindow 返回「把时长窗口设成 [min, max]」的策略副本。
//
// 负数归一成 0（不限）；min > max 时保持原值不动 —— 非法组合不许落库，
// 否则线上会变成「一条都不改派」，而运营看到的是自己刚填的两个数字。
func WithKivoSeedance25SecondsWindow(minSeconds, maxSeconds int) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	if minSeconds < 0 {
		minSeconds = 0
	}
	if maxSeconds < 0 {
		maxSeconds = 0
	}
	if minSeconds > 0 && maxSeconds > 0 && minSeconds > maxSeconds {
		return out
	}
	out.Seedance25KivoMinSeconds = minSeconds
	out.Seedance25KivoMaxSeconds = maxSeconds
	out.UpdatedAt = nowUnix()
	return out
}

// WithKivoSeedance25RoutedIncrement 返回「把本周期计数 +1」的策略副本（纯函数）。
//
// 跨周期时从 1 重新开始（旧计数自动作废，不需要额外的清零任务）。
// 计数**不许超过上限**：改派是并发发生的，两个请求可能同时读到「已送 9」
// （上限 10），各写 10 —— 那就多送了一单，超出运营给的额度。
func WithKivoSeedance25RoutedIncrement(now int64) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()

	next := kivoRoutedInCycle(out, now) + 1
	if out.Seedance25KivoMaxPerDay > 0 && next > out.Seedance25KivoMaxPerDay {
		next = out.Seedance25KivoMaxPerDay
	}
	out.Seedance25KivoRoutedCount = next
	out.Seedance25KivoCountDay = KivoSeedance25QuotaDayKey(now)
	out.UpdatedAt = nowUnix()
	return out
}

// KivoSeedance25MaxPerDay / MinSeconds / MaxSeconds 是三个配置项的读取器。
func KivoSeedance25MaxPerDay() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.Seedance25KivoMaxPerDay
}

func KivoSeedance25MinSeconds() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.Seedance25KivoMinSeconds
}

func KivoSeedance25MaxSeconds() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.Seedance25KivoMaxSeconds
}

// ── Merge* 系列：在**已有副本**上改字段（纯函数）────────────────────────
//
// 为什么需要它们：写入口一次请求可能同时改开关 + 三个配置项。
// 每个 With 构造都从「全局当前值」克隆，连续调用会互相覆盖
// （先 With 开关、再 With 上限 —— 上限那份是从旧全局克隆的，开关改动丢失）。
// Merge 系列只改自己那个字段，其余原样保留，调用方链起来即可。

// MergeKivoMaxPerDay 在 base 上设置每日上限（负数归一成 0 = 不限）。
func MergeKivoMaxPerDay(base Policy, maxPerDay int) Policy {
	if maxPerDay < 0 {
		maxPerDay = 0
	}
	base.Seedance25KivoMaxPerDay = maxPerDay
	base.UpdatedAt = nowUnix()
	return base
}

// MergeKivoSecondsWindow 在 base 上设置时长窗口（纯函数）。
//
// 只改传进来的那一侧：nil 表示「这次不动它」—— 卡片上两个输入框可以分开保存。
// 合并后若 min > max（两侧都 > 0）返回 ok=false，由调用方拒绝落库。
func MergeKivoSecondsWindow(base Policy, minSeconds, maxSeconds *int) (Policy, bool) {
	if minSeconds != nil {
		value := *minSeconds
		if value < 0 {
			value = 0
		}
		base.Seedance25KivoMinSeconds = value
	}
	if maxSeconds != nil {
		value := *maxSeconds
		if value < 0 {
			value = 0
		}
		base.Seedance25KivoMaxSeconds = value
	}
	if base.Seedance25KivoMinSeconds > 0 && base.Seedance25KivoMaxSeconds > 0 &&
		base.Seedance25KivoMinSeconds > base.Seedance25KivoMaxSeconds {
		return base, false
	}
	base.UpdatedAt = nowUnix()
	return base, true
}

// MergeKivoQuotaReset 在 base 上把本周期计数归零（纯函数）。
func MergeKivoQuotaReset(base Policy, now int64) Policy {
	base.Seedance25KivoRoutedCount = 0
	base.Seedance25KivoCountDay = KivoSeedance25QuotaDayKey(now)
	base.UpdatedAt = nowUnix()
	return base
}

// WithKivoSeedance25RoutedReset 返回「把本周期计数归零」的策略副本（纯函数）。
//
// 运营手动重新打开开关时调用 —— 与豆包链路「重新打开 = 新的一批额度」同一口径。
func WithKivoSeedance25RoutedReset(now int64) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.Seedance25KivoRoutedCount = 0
	out.Seedance25KivoCountDay = KivoSeedance25QuotaDayKey(now)
	out.UpdatedAt = nowUnix()
	return out
}
