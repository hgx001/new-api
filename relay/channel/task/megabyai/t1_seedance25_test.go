package megabyai

// ════════════════════════════════════════════════════════════════════════════
// T1-seedance-2.5-720（2026-12-02 接入 MegaAI）的能力契约
// ════════════════════════════════════════════════════════════════════════════
//
// 上游目录原文：「参考素材按条计费，不额外累加参考视频秒数；文生、图生和混合参考使用同一计费
// 单位。模型：T1-seedance-2.5-720。仅支持 720p；时长为 4～30 秒的 JSON 整数。画幅比例支持
// 21:9、16:9、9:16、1:1、4:3、3:4。参考图片最多 30 张、参考视频最多 10 段、参考音频最多 10 段，
// 素材合计不超过 50 份。」
//
// 本站对外 ¥4.5/次（用户 2026-12-02 口径「定价 4.5 一条」）。
//
// ⚠️ 它与 T3-seedance-2.5 是**同一上游的两个独立商品**（价格不同），不是别名：
//    - 能力表各自一份（改一个不该带偏另一个）；
//    - 不得互为 upstream 映射；
//    - 都只有 720p 一档，都不进分辨率档集合，都按 ModelPrice 一口价扣费。

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestT1Capabilities(t *testing.T) {
	caps := capabilityFor(T1Seedance25Model)

	assert.Equal(t, []string{"720p"}, caps.Resolutions,
		"T1 上游只支持 720p，480p/1080p 必须走不了")
	assert.Equal(t, "720p", caps.defaultResolution(),
		"未指定分辨率时必须显式下发 720p（不能落回 wan-3.0 的 480p）")
	assert.Empty(t, caps.SizeRatios,
		"只有一档、按次一口价：不得配 SizeRatios（否则按次价被乘倍率）")
	assert.Equal(t, 30, caps.MaxImages)
	assert.Equal(t, 10, caps.MaxVideos)
	assert.Equal(t, 10, caps.MaxAudios)
	assert.Equal(t, 4, caps.MinSeconds)
	assert.Equal(t, 30, caps.MaxSeconds)
}

// T1 与 T3 共用任务契约，但计价类别必须一致：都是固定按次、都不乘档位/秒数。
func TestT1BillingCategory(t *testing.T) {
	require.True(t, megabyaiUnifiedContractModels[T1Seedance25Model],
		"T1 走上游统一参数契约")
	require.False(t, megabyaiResolutionTierModels[T1Seedance25Model],
		"T1 只有一档，不能按分辨率档再乘倍率")
	require.False(t, megabyaiPerSecondModels[T1Seedance25Model],
		"T1 按条计费，不能按秒计价")
	require.Equal(t, T1Seedance25Model, megabyaiUpstreamModels[T1Seedance25Model],
		"对外名与上游名一致，兜底表也不能把它映射成别的商品")
}

// 两个商品不能互相顶掉：T3 仍然是 T3。
func TestT1AndT3AreDistinctProducts(t *testing.T) {
	require.NotEqual(t, T1Seedance25Model, T3Seedance25Model)
	require.NotEqual(t, megabyaiUpstreamModels[T1Seedance25Model],
		megabyaiUpstreamModels[T3Seedance25Model],
		"T1 与 T3 是不同的上游商品，不能互为别名")

	listed := map[string]bool{}
	for _, model := range (&TaskAdaptor{}).GetModelList() {
		listed[model] = true
	}
	assert.True(t, listed[T1Seedance25Model], "T1 必须在渠道模型清单里")
	assert.True(t, listed[T3Seedance25Model], "T3 不能被新模型挤出清单")
}

func TestT1ResolutionWhitelist(t *testing.T) {
	caps := capabilityFor(T1Seedance25Model)

	for _, ok := range []string{"720p", "720P", "720"} {
		resolution, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: ok}, caps)
		require.NoError(t, err, "分辨率 %q 应通过", ok)
		assert.Contains(t, caps.Resolutions, resolution)
	}

	for _, bad := range []string{"480p", "1080p"} {
		_, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: bad}, caps)
		require.Error(t, err, "T1 只有 720p，%s 必须显式 400 而不是静默改档", bad)
		assert.Contains(t, err.Error(), bad)
	}
}

func TestT1DurationRange(t *testing.T) {
	caps := capabilityFor(T1Seedance25Model)

	for _, seconds := range []int{4, 17, 30} {
		duration, err := resolveMegabyaiDuration(relaycommon.TaskSubmitReq{Duration: seconds}, caps)
		require.NoError(t, err, "%d 秒应在 4–30 区间内", seconds)
		require.NotNil(t, duration)
		assert.Equal(t, seconds, *duration)
	}

	for _, seconds := range []int{1, 3, 31} {
		_, err := resolveMegabyaiDuration(relaycommon.TaskSubmitReq{Duration: seconds}, caps)
		require.Error(t, err, "%d 秒越界，必须 400", seconds)
		assert.Contains(t, err.Error(), "4-30")
	}
}

// 对外名与上游名一致：没有任何 mapping 时也不能回落成 wan-3.0（否则会按 wan-3.0 的档位/计价走）。
func TestT1UpstreamModelIsItself(t *testing.T) {
	info := &relaycommon.RelayInfo{OriginModelName: T1Seedance25Model}
	require.Equal(t, T1Seedance25Model, resolveMegabyaiUpstreamModel(info))
}
