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
	// 互斥的另一半：打开豆包那一路时强制关闭 flash 那一路（见
	// WithKivoSeedance25FlashEnabled 的注释）。
	if enabled {
		out.Seedance25KivoFlashEnabled = false
	}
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

	return secondsWithinKivoWindow(minSeconds, maxSeconds, seconds)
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
	// 在副本上改，拒绝时把**原始 base** 原样返回：
	// 调用方拿到 ok=false 还会不会顺手落库是它的事，但本函数不能交回一份
	// 「已经写坏、只是被标了 false」的策略 —— 那是最容易被误存的形态。
	out := base
	if minSeconds != nil {
		value := *minSeconds
		if value < 0 {
			value = 0
		}
		out.Seedance25KivoMinSeconds = value
	}
	if maxSeconds != nil {
		value := *maxSeconds
		if value < 0 {
			value = 0
		}
		out.Seedance25KivoMaxSeconds = value
	}
	if out.Seedance25KivoMinSeconds > 0 && out.Seedance25KivoMaxSeconds > 0 &&
		out.Seedance25KivoMinSeconds > out.Seedance25KivoMaxSeconds {
		return base, false
	}
	out.UpdatedAt = nowUnix()
	return out, true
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

// WithKivoSeedance25RoutedIncrement 返回「把本周期计数 +1」的策略副本（纯函数）。
//
// 跨周期时从 1 重新开始（旧计数自动作废，不需要额外的清零任务）。
//
// ⚠️ 封顶（next 不超过上限）只是让**计数器**不出现 11/10 这种脏值，
// 它**挡不住**并发多送的单：判定在 middleware（读计数 → 决定改派），
// 计数在这里（受理成功后 +1），两处之间没有原子占位 —— 同一瞬间进来的
// N 条请求会全部读到「还没满」而一起送出去，超发上界 = 那一刻的并发数。
// 这是「计数只算真受理」口径的代价：宁可偶尔多送一两条，也不把校验失败/
// 被上游拒的单算进运营额度。要严格封顶就得加「改派前占位 + 失败回滚」，
// 那是另一套设计，改之前先对齐这个取舍（2026-12-06 审查确认未实现）。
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

// MergeKivoQuotaReset 在 base 上把本周期计数归零（纯函数）。
func MergeKivoQuotaReset(base Policy, now int64) Policy {
	base.Seedance25KivoRoutedCount = 0
	base.Seedance25KivoCountDay = KivoSeedance25QuotaDayKey(now)
	base.UpdatedAt = nowUnix()
	return base
}

// ── 第二个改派目标：T3-seedance-2.5-flash（2026-12-04 用户需求）───────────
//
// 用户原话：「kivo 路由到 T3-seedance-2.5-flash 这个开关也做一下手动控制和
// 豆包互斥，开这个就关闭豆包，然后也可以配置多少秒时长才路由的选项。」
//
// 两条路只能走一条：kivo 是同一个商品，开两个「目标」等于让它同时去两个
// 渠道 —— 实际生效的只会是代码里先判的那一个，运营却以为自己开了两个。

// KivoSeedance25FlashTargetModel 是第二个改派目标（MegaAI ch33/ch34 的对外名）。
//
// 与豆包那一路的区别（不要混用常量）：
//   - 只出 720p（豆包那路支持 480P/720P/1080P 三档）；
//   - 按次 ¥4.8 一口价（豆包那路按秒结算，但我们按源模型 kivo 的对客价收）；
//   - 收参考视频 / 参考音频（豆包那路只收参考图），上限 10 图 / 5 视频 / 5 音频。
const KivoSeedance25FlashTargetModel = "T3-seedance-2.5-flash"

// IsKivoSeedance25FlashEnabled 判断「kivo 是否改派 T3-seedance-2.5-flash」。
func IsKivoSeedance25FlashEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.Seedance25KivoFlashEnabled
}

// KivoSeedance25FlashMinSeconds / MaxSeconds 是 flash 那一路的时长窗口读取器。
func KivoSeedance25FlashMinSeconds() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.Seedance25KivoFlashMinSeconds
}

func KivoSeedance25FlashMaxSeconds() int {
	mu.RLock()
	defer mu.RUnlock()
	return current.Seedance25KivoFlashMaxSeconds
}

// KivoSeedance25FlashSecondsAllowed 判断某个时长是否落在 flash 那一路的窗口内。
//
// 语义与豆包那一路完全一致（闭区间、0 = 该侧不限、非法组合全挡），
// 但读的是**另一个字段组**：两条链路各有一套窗口，互不影响。
func KivoSeedance25FlashSecondsAllowed(seconds int) bool {
	mu.RLock()
	minSeconds := current.Seedance25KivoFlashMinSeconds
	maxSeconds := current.Seedance25KivoFlashMaxSeconds
	mu.RUnlock()
	return secondsWithinKivoWindow(minSeconds, maxSeconds, seconds)
}

// secondsWithinKivoWindow 是两条改派路共用的窗口判定（闭区间，0 = 不限）。
//
// 抽出来只为让「两套窗口语义一致」这件事只有一份实现：
// min > max（option 被 SQL 手改成非法组合）时全挡 —— 宁可全部不改派
// （走原链路，客户照常出片），也不要按一个说不清的窗口乱送。
func secondsWithinKivoWindow(minSeconds, maxSeconds, seconds int) bool {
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

// WithKivoSeedance25FlashEnabled 返回「把 flash 改派开关设成 enabled」的策略副本。
//
// 打开 flash 时**强制关闭豆包那一路**（互斥）：kivo 只有一个商品名，
// 同时改派到两个目标时实际只会命中先判的那个，另一个开关看着是开的却不生效。
func WithKivoSeedance25FlashEnabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.Seedance25KivoFlashEnabled = enabled
	if enabled {
		out.Seedance25KivoEnabled = false
	}
	out.UpdatedAt = nowUnix()
	return out
}

// MergeKivoDoubaoEnabled 在 base 上设置「豆包那一路」开关（纯函数）。
//
// 与 WithKivoSeedance25Enabled 的区别：那个从**全局当前值**克隆，调用方连续
// 改两个开关时会互相覆盖（先隐含地还原了对方刚改的字段）。写入口一次请求
// 可能同时改两路，必须用 Merge 在同一个 base 上链式合并。
//
// 互斥：打开豆包那一路时关闭 flash 那一路。
func MergeKivoDoubaoEnabled(base Policy, enabled bool) Policy {
	base.Seedance25KivoEnabled = enabled
	if enabled {
		base.Seedance25KivoFlashEnabled = false
	}
	base.UpdatedAt = nowUnix()
	return base
}

// MergeKivoFlashEnabled 在 base 上设置「flash 那一路」开关（纯函数）。
//
// 互斥的另一半：打开 flash 时关闭豆包那一路。
func MergeKivoFlashEnabled(base Policy, enabled bool) Policy {
	base.Seedance25KivoFlashEnabled = enabled
	if enabled {
		base.Seedance25KivoEnabled = false
	}
	base.UpdatedAt = nowUnix()
	return base
}

// MergeKivoFlashWindow 在 base 上设置 flash 那一路的时长窗口（纯函数）。
//
// 只改传进来的那一侧（nil = 这次不动它）；非法组合返回 ok=false 且原样返回 base。
func MergeKivoFlashWindow(base Policy, minSeconds, maxSeconds *int) (Policy, bool) {
	out := base
	if minSeconds != nil {
		value := *minSeconds
		if value < 0 {
			value = 0
		}
		out.Seedance25KivoFlashMinSeconds = value
	}
	if maxSeconds != nil {
		value := *maxSeconds
		if value < 0 {
			value = 0
		}
		out.Seedance25KivoFlashMaxSeconds = value
	}
	if out.Seedance25KivoFlashMinSeconds > 0 && out.Seedance25KivoFlashMaxSeconds > 0 &&
		out.Seedance25KivoFlashMinSeconds > out.Seedance25KivoFlashMaxSeconds {
		return base, false
	}
	out.UpdatedAt = nowUnix()
	return out, true
}
