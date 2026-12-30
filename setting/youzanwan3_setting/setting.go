// Package youzanwan3_setting 保存「有赞 Wan3 上游动态调价」的策略与最近一次同步结果。
//
// 为什么单独一个包而不是写进 ratio_setting：这份配置描述的是「怎么根据上游成本
// 算售价」这件事本身（加价规则、变动阈值、档位倍率），不是通用的倍率表；
// 而算出来的最终基准价仍然写回 ratio_setting 的 ModelPrice，计费链不用改。
//
// 数据流：
//
//	上游 GET /v1/models（成本 ⚡/秒）
//	  → controller.SyncYouzanWan3Pricing 按 Policy.Markup 算售价
//	  → 写 ModelPrice（基准档，USD/秒）+ 本包的 Ratios（各档相对倍率）
//	  → youzanwan3.EstimateBilling 读 Ratios 得到 size 倍率
package youzanwan3_setting

import (
	"sort"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// OptionKey 是这份配置在 options 表里的键名。
const OptionKey = "YouzanWan3Pricing"

// Policy 是自动调价策略。
type Policy struct {
	// Markup 每档加价（人民币/秒）。键是**上游模型 ID**，值是「档位 → 加价」。
	// 档位用 "*" 表示该模型所有档位统一加价。
	// 例：{"wan3.0-video-prime": {"720P": 0.10, "1080P": 0.10}}
	//
	// ⚠️ 键是**上游 ID**（如 wan-3.0），不是对外公开名（wan-3.0-yz）——
	// 因为加价是叠在「上游成本」上的，而成本由上游目录给出。
	Markup map[string]map[string]float64 `json:"markup"`
	// FixedPrices 是**人工钉死售价**的模型（键是**对外公开名**）。
	// 值是「档位 → 售价（人民币/秒）」。
	//
	// 为什么需要它：有些模型的价格是**对外承诺价**（例如 wan-3.0-yz 的
	// 720P ¥0.20/秒、1080P ¥0.25/秒），不能跟着上游成本浮动 ——
	// 上游一改成本，售价就跟着变，等于我们单方面改了客户已知的报价。
	// 这类模型由本表接管，同步任务只做「检测上游变更并告警」，不改价。
	//
	// ⚠️ 键是**对外公开名**（与 ModelPrice 的键一致），不是上游 ID。
	// 两者不同的模型（wan-3.0-yz ↔ wan-3.0）尤其不能搞混：
	// 写错键 = 钉死了一个不存在的模型，真模型反而被上游成本改价。
	FixedPrices map[string]map[string]float64 `json:"fixed_prices"`
	// MaxChangeRatio 单次变动幅度上限（相对当前售价）。超过则只告警不落库。
	// 0 表示不限制 —— 不建议，上游偶发错价会直接变成我们的售价。
	MaxChangeRatio float64 `json:"max_change_ratio"`
	// AutoApply 是否自动落库。false 时同步任务只记录差异、不写价。
	AutoApply bool `json:"auto_apply"`
	// Ratios 是最近一次同步算出的档位倍率（相对基准档，基准档恒为 1.0）。
	// 由同步任务写入，管理员改 markup 时不必填。
	// ⚠️ 键是**对外公开名**（EstimateBilling 按公开名读）。
	Ratios map[string]map[string]float64 `json:"ratios"`
	// UpdatedAt 最近一次成功同步的 Unix 时间戳，0 表示从未同步过。
	UpdatedAt int64 `json:"updated_at"`
}

// defaultPolicy 与代码里原来的常量保持一致，保证「没有这个 option 时行为不变」。
func defaultPolicy() Policy {
	return Policy{
		Markup: map[string]map[string]float64{
			"wan3.0-video":       {"*": 0.05},
			"wan3.0-video-prime": {"720P": 0.10, "1080P": 0.10},
			// 2026-11-18 上游新上架的两个**独立模型**（不是旧名改名）。
			// 加价规则与旧两名保持一致（同一档位定价口径）：标准版每档 +¥0.05，
			// prime 每档 +¥0.10（老板 2026-11-18 口径「沿用旧商品同价」）。
			//
			// ⚠️ SJ-wan3-prime **只有 720P 一个键**：
			// 上游 1080p/480p 实测均回 resolution_disabled（2026-11-18），
			// 我们不卖这两档。留一个 1080P 的加价键会造成「万一上游目录回 1080P
			// 就按一个我们根本不卖的档位算出售价」—— 直接删掉，让它 fail loud。
			//
			// ⚠️ 键是**上游 ID**：wan-3.0-yz 的上游 ID 是 wan-3.0。
			"wan-3.0":       {"*": 0.05},
			"SJ-wan3-prime": {"720P": 0.10},
			// hk-wan3（2026-11-19 接入）：上游 480P/720P/1080P = 0.11/0.21/0.41。
			// 老板口径「上游 + ¥0.07」，但 720P 另外钉死对外价 ¥0.25（= 成本 +0.04），
			// 所以这里的分档加价是 0.07 / 0.04 / 0.07 —— 与 FixedPrices 保持一致，
			// 万一将来把 hk-wan3 从 FixedPrices 拿掉，算出来的价也不会突然跳档。
			//
			// ⚠️ 2026-12-03：480P 对外价 0.18 → **0.168**（用户口径），其它两档不变。
			// 上游 /v1/models 不返回 hk-wan3 的按秒价（售价已钉死在 FixedPrices），
			// 所以 480P 的加价 = 0.168 − 0.11（2026-11-19 记录的上游成本）= 0.058。
			// 同步任务不会用它算价（hk-wan3 走 FixedPrices 覆盖分支），但保持一致
			// 才能保住「拿掉 FixedPrices 也不跳档」这条不变式。
			"hk-wan3": {"480P": 0.058, "720P": 0.04, "1080P": 0.07},
			// seedance-2.5-kivo（2026-11-30 接入）：上游 480p/720p/1080p = 0.20/0.35/1.00。
			// 用户口径「每档 +¥0.05/秒」→ 0.25 / 0.40 / 1.05。
			// ⚠️ 上游 4k 档（1.80）不卖，所以这里**不写 4K 键** —— 与 SJ-wan3-prime
			// 同一条规矩：不卖的档不配加价，万一上游目录多出来一档也不会被静默计价。
			"seedance-2.5-kivo": {"*": 0.05},
			// wan3.0-video-px（2026-12-06 上架）：固定 720P、¥4.5/条。
			// 上游 720P 成本 ¥3.5/条 → 加价 = 4.5 − 3.5 = 1.0。键只有 720P：
			// 480P / 1080P 不卖（见 wan30PxResolutionSizeRatio），不配加价键，
			// 万一上游目录多出一档也不会被静默计价 —— 与 SJ-wan3-prime 同规矩。
			// 键是上游 ID，px 公开名 == 上游 ID。
			"wan3.0-video-px": {"720P": 1.0},
			// happywan / -prime（2026-12-08 接入）：上游**按秒 + 分辨率档**，
			// 成本 0.13/0.26/0.52 与 0.208/0.416/0.819（元/秒），
			// 用户口径「跟上游对齐，每一档 +¥0.05」→ 每档加价恒 0.05。
			//
			// ⚠️ 上游 /v1/models 不返回这两个模型的价（只有 /api/pricing 的
			// billing_expr），同步任务会跳过它们；对外报价钉在 FixedPrices。
			// 这里保留同口径加价，保住「拿掉 FixedPrices 也不跳档」这条不变式。
			"happywan":       {"*": 0.05},
			"happywan-prime": {"*": 0.05},
			// happywan-orbi / z-happywan-prime（2026-12-18 接入）：
			// 上游按输出秒数计费，成本 0.116/0.185/0.277 与 0.156/0.234/0.351（元/秒），
			// 用户口径「上游每档 +¥0.05/秒」→ 每档加价恒 0.05。
			// 2026-12-28 分组统一定价（用户口径「带 prime 的是另外一组，分开统一」）：
			// 非 prime 组统一到 happywan 0.18/0.31/0.57；prime 组统一到
			// happywan-prime 0.258/0.466/0.869。Markup 同步保持「对外价 − 上游成本」，
			// 保住「拿掉 FixedPrices 也不跳档」的不变式。
			"happywan-orbi":    {"480P": 0.064, "720P": 0.125, "1080P": 0.293},
			"z-happywan-prime": {"480P": 0.102, "720P": 0.232, "1080P": 0.518},
			// o-happywan（2026-12-28 接入，2026-12-30 上游涨价至 3/4/5）：
			// 上游按条 3/4/5 元，对外每档 +¥1/条 → 4/5/6 元/条。
			"o-happywan": {"480P": 1.0, "720P": 1.0, "1080P": 1.0},
			// sd2.5-yg（2026-12-12 接入）：上游**按条 ¥3.0/条**
			// （480p / 720p × 有无参考视频四个 tier 同成本）。
			// 对外（2026-12-13 用户口径）480P ¥4.50 / 720P ¥5.00
			// → 每档加价 = 4.5 − 3.0 = 1.5、5.0 − 3.0 = 2.0。
			// ⚠️ 按条模型：加价单位是「元/条」，与按秒模型的 ¥/秒 不同口径。
			// 不卖 1080P，不配 1080P 键（与 SJ-wan3-prime 同规矩）。
			"sd2.5-yg": {"480P": 1.5, "720P": 2.0},
		},
		// FixedPrices 钉死对外承诺价的模型（键是**对外公开名**）。
		//
		// wan-3.0-yz（老板 2026-11-18 定）：720P ¥0.20/秒、1080P ¥0.25/秒。
		// 这两个价是**对外报价**，不随上游成本浮动 —— 放进 FixedPrices 后，
		// 同步任务遇到它只告警、不改 ModelPrice。
		//
		// ⚠️ 上游 ID 是 wan-3.0、对外名是 wan-3.0-yz，这里必须写**对外名**：
		// ModelPrice 的键与 EstimateBilling 读倍率的键都是对外名。
		FixedPrices: map[string]map[string]float64{
			"wan-3.0-yz": {"720P": 0.20, "1080P": 0.25},
			// hk-wan3（2026-11-19 老板口径）：720P ¥0.25/秒 是对外报价；
			// 480P / 1080P 按「上游 + ¥0.07」→ ¥0.18 / ¥0.48。
			//
			// ⚠️ 2026-12-03：480P ¥0.18 → **¥0.168**（用户口径），720P / 1080P 不变。
			// 480P 是**基准档**（最低价档），ModelPrice 按它配 → 改它会同时改
			// 其它两档的相对倍率，Ratios 必须同步（见下方 Ratios）。
			"hk-wan3": {"480P": 0.168, "720P": 0.25, "1080P": 0.48},
			// seedance-2.5-kivo（用户 2026-11-30 口径）：每档 +¥0.05/秒。
			"seedance-2.5-kivo": {"480P": 0.25, "720P": 0.40, "1080P": 1.05},
			// wan3.0-video-px（老板 2026-12-06 定价）：固定 720P、**¥4.5/条**。
			// ⚠️ 按条模型：值单位是「人民币/条」（不是注释头里的 ¥/秒 ——
			// 那是按秒模型的历史口径）。只写 720P 一个键 = 只卖这一档；
			// 同步任务的 FixedPriceModels 分支会据此钉死
			// ModelPrice = 4.5/7.3 = 0.6164383561643836、Ratios = {"720P": 1.0}，
			// 上游改成本也改不动对外报价。
			"wan3.0-video-px": {"720P": 4.5},
			// happywan / -prime（用户 2026-12-08 定价）：**按秒**，
			// 上游每档 +¥0.05/秒：
			//	 happywan        0.18 / 0.31 / 0.57 元/秒
			//	 happywan-prime  0.258 / 0.466 / 0.869 元/秒
			// ⚠️ 参考视频时长也按这个秒价计费（上游 billing_expr 并
			// input_video_seconds），与 hk-wan3/kivo「参考视频免费」不同。
			// 两个模型**不是别名关系**：两套成本、两套售价，不要互相跟价。
			"happywan":       {"480P": 0.18, "720P": 0.31, "1080P": 0.57},
			"happywan-prime": {"480P": 0.258, "720P": 0.466, "1080P": 0.869},
			// happywan-orbi / z-happywan-prime（2026-12-18 定价）：按**输出秒数**，
			// 上游每档 +¥0.05/秒：
			//	 happywan-orbi    0.166 / 0.235 / 0.327 元/秒
			//	 z-happywan-prime 0.206 / 0.284 / 0.401 元/秒
			// ⚠️ 参考视频不另计时长（上游 billing_expr 只乘 output_seconds）。
			// 2026-12-28 分组统一（元/秒，各自计费口径不变）：
			//   非 prime 组：happywan / happywan-orbi → 0.18 / 0.31 / 0.57
			//   prime 组：happywan-prime / z-happywan-prime → 0.258 / 0.466 / 0.869
			"happywan-orbi":    {"480P": 0.18, "720P": 0.31, "1080P": 0.57},
			"z-happywan-prime": {"480P": 0.258, "720P": 0.466, "1080P": 0.869},
			// o-happywan（2026-12-28 接入，2026-12-30 上游涨价至 3/4/5）：
			// **按条 + 分辨率档**（元/条，不是元/秒），上游 3/4/5 元每档 +¥1
			// → 对外 4/5/6 元/条，有无参考视频同价。
			"o-happywan": {"480P": 4.0, "720P": 5.0, "1080P": 6.0},
			// sd2.5-yg（2026-12-13 用户定价）：按条，480P **¥4.50** / 720P **¥5.00**。
			// ⚠️ 值单位是「人民币/条」。最低档 480P 是**基准档** →
			// ModelPrice 钉为 4.5/7.3 = 0.6164383561643836，
			// 720P 倍率 5.00/4.50 ≈ 1.111111（由下面的 Ratios 与 adaptor 常量共同决定）。
			// 钉死后同步任务只告警、不改价 —— 上游改成本也改不动对外报价。
			"sd2.5-yg": {"480P": 4.5, "720P": 5.0},
		},
		MaxChangeRatio: 0.30,
		AutoApply:      true,
		Ratios: map[string]map[string]float64{
			"wan3.0-video":       {"480P": 1.0, "720P": 1.0, "1080P": 1.0},
			"wan3.0-video-prime": {"720P": 1.0, "1080P": 1.2},
			// wan-3.0-yz：720P ¥0.20/秒、1080P ¥0.25/秒 → 倍率 = 0.25/0.20 = 1.25。
			"wan-3.0-yz": {"720P": 1.0, "1080P": 1.25},
			// SJ-wan3-prime：上游仅 720P 一档（1080p/480p 被禁用）→ 倍率恒为 1。
			"SJ-wan3-prime": {"720P": 1.0},
			// hk-wan3：基准档 480P ¥0.168（2026-12-03 由 0.18 下调）→
			// 720P 0.25/0.168、1080P 0.48/0.168。
			// ⚠️ 基准档是**最低价档**，改它必须同步改这两个倍率 ——
			// 只改 ModelPrice 不改倍率，720P 会变成 0.25×旧倍率（涨价）。
			"hk-wan3": {"480P": 1.0, "720P": 0.25 / 0.168, "1080P": 0.48 / 0.168},
			// seedance-2.5-kivo：基准档 **480P**（最低价档，与 ModelPrice 同口径），
			// 720P 0.40/0.25 = 1.6、1080P 1.05/0.25 = 4.2。
			"seedance-2.5-kivo": {"480P": 1.0, "720P": 1.6, "1080P": 4.2},
			// wan3.0-video-px：固定 720P 单档 → 倍率恒 1（同步任务会按
			// FixedPrices 重写为同样的 {"720P": 1.0}，这里是同步跑起来前的兜底）。
			"wan3.0-video-px": {"720P": 1.0},
			// happywan 两档：基准档 = **480P**（最低价档，广场徽标挂最低档，
			// 与 hk-wan3/kivo 同口径），720P/1080P 用相对倍率：
			//   - happywan       0.31/0.18 ≈ 1.722222、0.57/0.18 ≈ 3.166667
			//   - happywan-prime 0.466/0.258 ≈ 1.806202、0.869/0.258 ≈ 3.368217
			// ⚠️ 与 ModelPrice 成对：ModelPrice = 480P 秒单价 / 7.3。
			"happywan":       {"480P": 1.0, "720P": 0.31 / 0.18, "1080P": 0.57 / 0.18},
			"happywan-prime": {"480P": 1.0, "720P": 0.466 / 0.258, "1080P": 0.869 / 0.258},
			// happywan-orbi / z-happywan-prime：基准档 480P（最低价档），
			// 720P/1080P 用相对倍率：
			//   - happywan-orbi    0.235/0.166、0.327/0.166
			//   - z-happywan-prime 0.284/0.206、0.401/0.206
			"happywan-orbi":    {"480P": 1.0, "720P": 0.31 / 0.18, "1080P": 0.57 / 0.18},
			"z-happywan-prime": {"480P": 1.0, "720P": 0.466 / 0.258, "1080P": 0.869 / 0.258},
			// o-happywan 按条 + 分辨率档：基准档 480P ¥4，720P 5/4、1080P 6/4。
			"o-happywan": {"480P": 1.0, "720P": 5.0 / 4.0, "1080P": 6.0 / 4.0},
			// sd2.5-yg：基准档 480P ¥4.50（最低价档）→
			// 720P 倍率 = 5.00/4.50 ≈ 1.111111。
			// ⚠️ 基准档是**最低价档**，改它要同步改 720P 倍率与实际售价。
			"sd2.5-yg": {"480P": 1.0, "720P": 5.0 / 4.5},
		},
	}
}

var (
	mu      sync.RWMutex
	current = defaultPolicy()
)

// Get 返回当前策略的深拷贝，调用方随便改都不会影响全局状态。
func Get() Policy {
	mu.RLock()
	defer mu.RUnlock()
	return clonePolicy(current)
}

// MarshalJSONString 把当前策略序列化成 JSON（写回 option 用）。
func MarshalJSONString() string {
	mu.RLock()
	defer mu.RUnlock()
	encoded, err := common.Marshal(current)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// UpdateFromJSONString 用管理员提交的 JSON 覆盖策略。
//
// 只覆盖「策略」部分：如果提交内容里没带 ratios（管理员通常只改加价规则），
// 就保留当前同步出来的倍率，避免一次改配置把算好的档差清空。
func UpdateFromJSONString(jsonStr string) error {
	var parsed Policy
	if err := common.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if parsed.Markup == nil {
		parsed.Markup = current.Markup
	}
	if parsed.Ratios == nil {
		parsed.Ratios = current.Ratios
		parsed.UpdatedAt = current.UpdatedAt
	}
	// FixedPrices 同样要保留：数据库里已有的 option（老版本写入的）根本没有
	// fixed_prices 字段，解析出来是 nil。若不在这里兜住，一次「改加价规则」的
	// 保存就会把钉死价清空 —— 对外承诺价随后被上游成本改写，且无任何痕迹。
	if parsed.FixedPrices == nil {
		parsed.FixedPrices = current.FixedPrices
	}
	current = parsed
	return nil
}

// SetRatios 记录一次成功同步的结果（同步任务专用）。
func SetRatios(ratios map[string]map[string]float64, updatedAt int64) {
	mu.Lock()
	defer mu.Unlock()
	if ratios != nil {
		current.Ratios = cloneNested(ratios)
	}
	current.UpdatedAt = updatedAt
}

// GetResolutionRatio 返回某模型某档位的相对倍率。
// 第二个返回值为 false 表示没有配置 —— 调用方应回退到代码里的默认常量。
func GetResolutionRatio(modelName, resolution string) (float64, bool) {
	mu.RLock()
	defer mu.RUnlock()
	byResolution, ok := current.Ratios[modelName]
	if !ok {
		return 0, false
	}
	ratio, ok := byResolution[resolution]
	if !ok || ratio <= 0 {
		return 0, false
	}
	return ratio, true
}

// GetFixedPrice 返回某模型某档位的**钉死售价**（人民币/秒）。
// 第二个返回值为 false 表示这个模型不走钉死价（由上游成本 + 加价决定）。
func GetFixedPrice(modelName, resolution string) (float64, bool) {
	mu.RLock()
	defer mu.RUnlock()
	byResolution, ok := current.FixedPrices[modelName]
	if !ok {
		return 0, false
	}
	if value, ok := byResolution[resolution]; ok {
		return value, true
	}
	if value, ok := byResolution["*"]; ok {
		return value, true
	}
	return 0, false
}

// HasFixedPrices 判断有没有任何模型走钉死价。
func HasFixedPrices() bool {
	mu.RLock()
	defer mu.RUnlock()
	return len(current.FixedPrices) > 0
}

// FixedPriceModels 列出所有走钉死价的模型（对外公开名）。
func FixedPriceModels() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(current.FixedPrices))
	for name := range current.FixedPrices {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// MarkupFor 返回某模型某档位的加价（人民币/秒）。
// 精确档位优先，其次回退到 "*"。
func MarkupFor(modelName, resolution string) (float64, bool) {
	mu.RLock()
	defer mu.RUnlock()
	byResolution, ok := current.Markup[modelName]
	if !ok {
		return 0, false
	}
	if value, ok := byResolution[resolution]; ok {
		return value, true
	}
	if value, ok := byResolution["*"]; ok {
		return value, true
	}
	return 0, false
}

func clonePolicy(p Policy) Policy {
	p.Markup = cloneNested(p.Markup)
	p.Ratios = cloneNested(p.Ratios)
	return p
}

func cloneNested(src map[string]map[string]float64) map[string]map[string]float64 {
	if src == nil {
		return nil
	}
	dst := make(map[string]map[string]float64, len(src))
	for key, inner := range src {
		copied := make(map[string]float64, len(inner))
		for k, v := range inner {
			copied[k] = v
		}
		dst[key] = copied
	}
	return dst
}
