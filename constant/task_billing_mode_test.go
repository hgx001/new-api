package constant

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 「按次计费」统一判据的测试。
//
// 背景（2026-11-02 上架 seedance2.5-活动 时发现）：
// 计费链上有三处独立判定「这个模型是不是按次计费」——
//
//	relay/relay_task.go:218    预扣前是否应用 OtherRatios 倍率
//	service/task_billing.go:25 日志文案写「按次计费」还是「计算参数：seconds: N」
//	controller/relay.go:603     轮询阶段是否跳过差额结算
//
// 三处判据一旦不同步，后果都是**静默错价**，没有报错：
//   - 计费处判按次、日志处判按秒 → 账单金额对，但日志文案骗人；
//   - 计费处判按秒、日志处判按次 → 真实超收，日志还写着「按次计费」，事后对账更难查；
//   - 计费处判按次、轮询处判按秒 → 轮询阶段按完成态重算，¥4.5 的固定价被改写。
//
// 所以判据必须收敛成**一个函数**（constant.IsTaskPerCallModel）。

// 能力组按次成员必须被识别为按次档。
func TestIsTaskPerCallModel_Seedance25HuoDong(t *testing.T) {
	require.True(t, IsTaskPerCallModel(Seedance25HuoDongModel),
		"活动版是按次档（¥4.5/次），必须被识别为按次计费")
}

// 母本是按秒档，绝不能被误判为按次 ——
// 误判的后果是「少收 29 秒的钱」（¥0.20 而不是 ¥6.00），同样是无声的钱差。
func TestIsTaskPerCallModel_MotherModelIsNotPerCall(t *testing.T) {
	require.False(t, IsTaskPerCallModel(Seedance25TeHuiModel),
		"母本是按秒档，被误判成按次就会少收钱")
}

// 首尾空格必须容忍：生产上真出现过「 seedance2.5-特惠」这种请求
// （model/log.go 记着同一个事故）。
func TestIsTaskPerCallModel_TrimsSpace(t *testing.T) {
	require.True(t, IsTaskPerCallModel("  "+Seedance25HuoDongModel+"  "),
		"首尾空格必须被容忍，否则同一个模型会因空格不同而计费口径不同")
}

// TASK_PRICE_PATCH 环境变量命中的模型也必须被识别为按次档。
//
// 这是站内既有的按次模型先例（sora 等）—— 判据不能只认能力组。
func TestIsTaskPerCallModel_TaskPricePatchHit(t *testing.T) {
	previous := TaskPricePatches
	TaskPricePatches = []string{"sora-2", " patch-model "}
	t.Cleanup(func() { TaskPricePatches = previous })

	require.True(t, IsTaskPerCallModel("sora-2"),
		"TASK_PRICE_PATCH 命中的模型是按次档")
	require.True(t, IsTaskPerCallModel("patch-model"),
		"TASK_PRICE_PATCH 里的空白必须被 Trim（common/init.go 读 env 时已 Trim，这里再兜一层）")
	require.False(t, IsTaskPerCallModel("other-model"),
		"没命中的模型不是按次档")
}

// 空串不是按次档 —— 判据被空模型名误命中会让「查不到价的模型」变成按次，
// 那是静默免单。
func TestIsTaskPerCallModel_EmptyIsNotPerCall(t *testing.T) {
	assert.False(t, IsTaskPerCallModel(""))
	assert.False(t, IsTaskPerCallModel("   "))
}

// 族外的一口价商品：豆包官网 Seedance 2.5 Flash（2026-11-23 用户口径
// 「价格改为 4 元/条、支持 4-30 秒」）。
//
// 它不在 seedance2.5 促销族里（不同官网、不同账号池），但售价确实是一口价：
// 4 秒与 30 秒同价 ¥4.0，所以必须进 TaskPerCallModels —— 否则
// relay_task.go 的 mergeEstimatedRatios / applyBillingRatios 会把 future 的
// seconds 倍率乘上去，¥4.0 直接变成 ¥4.0 × 30。
func TestIsTaskPerCallModel_Doubao25Flash(t *testing.T) {
	require.True(t, IsTaskPerCallModel("seedance-2-5-flash"),
		"2.5 Flash 2026-11-23 起按条 ¥4.0，必须被识别为按次计费")
	require.True(t, IsTaskPerCallModel(" seedance-2-5-flash "),
		"首尾空格仍应命中")

	// 两个近名仍按秒：25 Flash 的名单不得把 2.0 系列带成按次。
	for _, other := range []string{"seedance-2-0", "seedance-2-0-fast"} {
		require.False(t, IsTaskPerCallModel(other),
			"%s 仍是按秒档，不得被 2.5 Flash 的名单带偏", other)
	}
}

// 族外的普通按秒模型不能被误判。
func TestIsTaskPerCallModel_IgnoresRegularModels(t *testing.T) {
	for _, model := range []string{
		"wan3.0-video",
		"wan3.0-720p-特惠",
		"seedance-2-5",
		"gpt-4o",
	} {
		assert.False(t, IsTaskPerCallModel(model), "%s 不是按次档", model)
	}
}

// 与能力组的按次判定必须一致（防止两处判据漂移）。
func TestIsTaskPerCallModel_AgreesWithCapabilityGroup(t *testing.T) {
	assert.True(t, IsTaskPerCallModel(Seedance25HuoDongModel),
		"能力组判按次的，统一判据也必须判按次")
	assert.Equal(t, IsSeedance25PerCall(Seedance25HuoDongModel),
		IsTaskPerCallModel(Seedance25HuoDongModel),
		"两个判据对能力组成员必须给出相同结论")
}

// MegaAI 渠道的按次一口价档必须在统一判据里被识别（2026-12-07 补登）。
//
// 背景：T3-flash / T5 / T1 / ak 一直是「按次一口价」（只出 720p，
// 售价与时长无关），但此前不在 TaskPerCallModels 里 —— 它们只靠
// megabyai adaptor 自己 EstimateBilling 返回 nil 来保证不被乘倍率。
// 那层保护是**单点**：只要将来有任何一条路由规则为它们补了
// ContextKeyRouteBillingSeconds，applyRouteBillingSeconds 就会照补，
// ¥4.8 一口价被乘成 ¥4.8 × 30 = ¥144（超收 30 倍，无报错）。
func TestIsTaskPerCallModel_MegaAIPerCallTiers(t *testing.T) {
	for _, model := range []string{
		"T3-seedance-2.5-flash", // ¥4.80/次（上游 ¥3.8）
		"T3-seedance-2.5-特惠",    // 对外壳，实际执行落 flash，同价
		"T5-seedance-2.5",       // ¥7.00/次（上游 ¥5.5）
		"T1-seedance-2.5-720",   // ¥4.50/次
		"T1-seedance-2.6-flash", // ¥4.00/次
		"ak-seedance2.5",        // ¥5.00/次（米粒 API，type=72）
	} {
		require.True(t, IsTaskPerCallModel(model),
			"%s 是按次一口价档，必须被识别为按次计费", model)
		require.True(t, IsTaskPerCallModel("  "+model+"  "),
			"%s 首尾空格仍应命中", model)
	}
}

// wan3.0-video-px：有赞 Wan3 的「按条 + 固定 720P」商品（¥4.50/条）。
func TestIsTaskPerCallModel_Wan30Px(t *testing.T) {
	require.True(t, IsTaskPerCallModel("wan3.0-video-px"),
		"px 是按条固定价商品，必须被识别为按次计费")
}

// 按次名单不能把按秒档带偏 —— 这一条比正向用例更重要。
//
// 按秒档被误判成按次的后果是「少收钱」：seedance-2.5-kivo 30 秒
// 应收 ¥7.5（¥0.25/秒），判成按次后只收 ¥0.25（少收 29 秒的钱）。
// 生产台账已逐条核验过 kivo 的实扣额（30s=¥7.5 / 26s=¥6.5 / 18s=¥4.5），
// 这条用例是防止补登时误伤。
func TestIsTaskPerCallModel_PerSecondTiersNotAffected(t *testing.T) {
	for _, model := range []string{
		"seedance-2.5-kivo",  // ¥0.25/秒起（三档分辨率）
		"seedance2.5-特惠",     // 族内母本，按秒
		"hk-wan3",            // ¥0.168/秒起
		"wan3.0-video",       // ¥0.23/秒
		"wan3.0-video-prime", // 按秒分档
		"seedance-2-0",       // 按秒
		"seedance-2.5",       // 按秒
	} {
		require.False(t, IsTaskPerCallModel(model),
			"%s 是按秒档，被误判成按次就会少收钱", model)
	}
}

// T3-seedance-2.5（母本）不是按次档 —— 它已被 flash 取代，
// 且上游 12-03 起返回 409「模型维护中」。
func TestIsTaskPerCallModel_T3MotherNotPerCall(t *testing.T) {
	assert.False(t, IsTaskPerCallModel("T3-seedance-2.5"),
		"T3 母本不在按次名单里（已被 flash 取代）")
}
