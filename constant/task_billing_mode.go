package constant

import "strings"

// ════════════════════════════════════════════════════════════════════════════
// 「按次计费」判据 —— 计费链的统一口径
// ════════════════════════════════════════════════════════════════════════════
//
// 为什么需要这个文件：计费链上有**三处**独立判定「这个模型是不是按次计费」，
// 以前各写各的：
//
//	relay/relay_task.go:218       预扣前是否应用 OtherRatios 倍率
//	service/task_billing.go:25    日志文案写「按次计费」还是「计算参数：seconds: N」
//	controller/relay.go:603        轮询阶段是否跳过差额结算
//
// 三处判据一旦不同步，后果都是**静默错价**，而且没有任何报错：
//   - 计费处判按次、日志处判按秒 → 账单金额对，但日志文案骗人，排查时被带偏；
//   - 计费处判按秒、日志处判按次 → 真实超收，但日志写着「按次计费」，事后对账更难查；
//   - 计费处判按次、轮询处判按秒 → 轮询阶段按完成态重算，¥4.5 的固定价被改写。
//
// 所以这里把判据收敛成**一个函数**，三处都调它。
//
// 覆盖三类按次模型：
//
//  1. **能力组按次成员**（constant.IsSeedance25PerCall）
//     seedance2.5-活动 等「一口价」档位 —— 售价固定、不乘任何倍率。
//
//  2. **站内非能力组的一口价商品**（constant.TaskPerCallModels）
//     豆包官网 seedance-2-5-flash 等：不属于任何「同货源两售价」的能力族，
//     但售价确实是按条一口价，不能乘时长/分辨率倍率。
//
//  3. **TASK_PRICE_PATCH 环境变量命中**（constant.TaskPricePatches）
//     站内的 sora 等历史按次模型。它是 env 不是 option，改完要重启容器
//     （见 common/init.go）。本函数读的是**当前进程内**的变量值。
//
// ⚠️ 为什么不把 TaskPricePatches 也收进能力组：它是运维通过环境变量注入的
// 运行时名单，能力组是编译期常量。两者语义不同，但**判定结果必须一致** ——
// 所以统一在这里汇合。
//
// ⚠️ 判据一律用「计费口径模型名」（RelayInfo.BillingModelName = 客户请求的
// 源模型），**不是**实际执行的模型。改派后两者不同：用执行模型判定会让
// 「按次档被改派到按秒链路」时结论漂移 —— 母本（按秒）被改派到按次链路会漏补秒数
// （少收钱），活动版（按次）被改派到按秒链路会乘上秒数（超收 30 倍）。

// TaskPerCallModels 是**不属于任何能力组、但按一口价售卖**的模型名单。
//
// 与能力组（Seedance25PerCallModels）的分工：能力组是「同一货源两种售价形态」的
// 领域定义，会被档位校验、脱敏、广场白名单等多处共用；这里只是**计价口径** ——
// 模型的能力表与别的渠道档位无关，不需要进任何族。
//
// ⚠️ 进这个名单的**前提**是 adaptor 的 EstimateBilling 不再返回任何倍率：
// 两边不一致会静默错价（名单说按次、adaptor 给了 seconds → 本函数只负责
// 挡倍率合并与差额结算，改不回来那笔 ¥4.0 × 30 秒的预扣）。
//
// ⚠️ 2026-12-07 补登 MegaAI 渠道的按次档（T3-flash / T5 / T1 / ak）：
//
//	这几个商品一直都是「按次一口价」（上游只出 720p、时长 4–30 秒，
//	售价与时长无关），但此前**不在**本名单里 —— 它们只靠 megabyai adaptor
//	自己 EstimateBilling 返回 nil 来保证不被乘倍率。
//
//	那层保护是**单点**：只要将来有任何一条路由规则为它们补了
//	ContextKeyRouteBillingSeconds（改派链路补秒数的通用机制），
//	applyRouteBillingSeconds 会因为 IsTaskPerCallModel 判 false 而**照补**，
//	于是 ¥4.8 一口价被乘成 ¥4.8 × 30 = ¥144 —— 超收 30 倍，且没有任何报错，
//	只能靠客户投诉 + 对账发现。
//
//	现状核对（2026-12-07）：
//	  - 手动改派（middleware/seedance25_manual_route.go）用的是**另一套**
//	    显式分支 isManualRoutePerSecondSource（kivo 按秒、其余按次），
//	    不依赖本名单 → 当前**没有**正在发生的错价；
//	  - 但 relay_task.go 的三道防线（mergeEstimatedRatios /
//	    applyRouteBillingSeconds / applyBillingRatios / resolveSubmitQuota）
//	    全部走本名单 → 补一个不漏的兜底，否则「改派目标换了」就会静默错价。
//
//	所以这里补登：让「按次一口价」这件事在**判据层**有单一真相源，
//	而不是散落在各 adaptor 的 EstimateBilling 里各自保证。
var TaskPerCallModels = map[string]bool{
	// 豆包官网 Seedance 2.5 Flash：2026-11-23 用户口径「¥4/条、支持 4–30 秒」，
	// 售价与时长解耦（4 秒与 30 秒同价）。
	"seedance-2-5-flash": true,

	// ── MegaAI 渠道（type=64）的按次一口价档 ──
	//
	// 全部只出 720p、时长 4–30 秒，售价与时长/分辨率无关。
	// 对外价见 setting/ratio_setting/model_ratio.go（ModelPrice）：
	//   T3-seedance-2.5-flash  ¥4.80/次（上游 ¥3.8）
	//   T5-seedance-2.5        ¥7.00/次（上游 ¥5.5）
	//   T1-seedance-2.5-720    ¥4.50/次
	//   ak-seedance2.5         ¥5.00/次（米粒 API，type=72）
	//
	// ⚠️ T3-seedance-2.5（母本）**不列**：它已被 flash 取代（上游 12-03 起
	// 返回 409「模型维护中」），且母本不是任何改派开关的源模型。
	"T3-seedance-2.5-flash": true,
	"T5-seedance-2.5":       true,
	"T1-seedance-2.5-720":   true,
	"ak-seedance2.5":        true,

	// T3-seedance-2.5-特惠：对外「特惠」壳，实际执行落到 flash（见
	// megabyai/constants.go::T3Seedance25TehuiModel），同价同口径按次。
	// 三个名字（T3-seedance-2.5 / -特惠 / -flash）都对外可调，判据必须一起覆盖。
	"T3-seedance-2.5-特惠": true,

	// wan3.0-video-px：有赞 Wan3 渠道的「按条 + 固定 720P」商品
	// （2026-12-06 上架，对外 ¥4.50/条，不随时长/画幅变化）。
	// ⚠️ 它在 youzanwan3 adaptor 里**直连**时 EstimateBilling 返回 {"size": 1}
	//（倍率恒 1，等价于不乘），所以直连路径本来就安全；
	// 但改派路径（促销族 → px）会按源模型口径补 seconds + size ——
	// 那条路径下 px 是**目标**不是计费口径，计费口径仍是源模型（按秒），
	// 不受本名单影响。
	// 补登的价值：px 直连时若将来有人给 EstimateBilling 加了 seconds，
	// 本名单能挡住「¥4.5/条 × 30 秒 = ¥135」的超收。
	"wan3.0-video-px": true,

	// sd2.5-yg（有赞 SD2.5 内卷专供，2026-12-12 上架）：上游 billing_expr 四个
	// tier 全是 per_call 3.0（480p/720p × 有无参考视频同价），对外 **¥4.5/条**。
	//
	// ⚠️ adaptor 的 EstimateBilling 对它返回 **nil**，两边必须一致：名单说按次、
	// adaptor 却给了 seconds → 本函数只负责挡倍率合并与差额结算，描不回
	// 那笔 ¥4.5 × 30 秒 = ¥135 的预扣。
	//
	// 它**不是** seedance2.5 促销族成员（不进 Seedance25PerCallModels）：
	// 那个族是「同一货源两种售价形态」的领域定义，带一整套档位锁定规则；
	// sd2.5-yg 是上游独立商品，480p/720p 两档都卖、4–30 秒逐秒可选。
	"sd2.5-yg": true,
}

// IsTaskPerCallModel 判断模型是否按「次」计费。
//
// 返回 true 意味着：
//   - 售价是**一口价**，不乘时长倍率、不乘分辨率倍率；
//   - 计费链不得应用 OtherRatios；
//   - 提交后不得按 adaptor 返回的倍率重算额度；
//   - 轮询阶段不得做完成态差额结算；
//   - 日志文案写「按次计费」。
//
// 空串返回 false（不是按次档）。
func IsTaskPerCallModel(model string) bool {
	target := strings.TrimSpace(model)
	if target == "" {
		return false
	}
	// 能力组按次成员：seedance2.5 促销族的按次档。
	if IsSeedance25PerCall(target) {
		return true
	}
	// 非能力组的一口价商品（豆包 2.5 Flash 等）。
	if TaskPerCallModels[target] {
		return true
	}
	// TASK_PRICE_PATCH 环境变量命中：站内的历史按次模型（sora 等）。
	for _, name := range TaskPricePatches {
		if strings.TrimSpace(name) == target {
			return true
		}
	}
	return false
}
