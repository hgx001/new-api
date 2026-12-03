package megabyai

// ════════════════════════════════════════════════════════════════════════════
// T5-seedance-2.5（2026-12-02 接入 MegaAI）的能力契约
// ════════════════════════════════════════════════════════════════════════════
//
// 上游目录（/api/pricing）原文：「30图10视频10音频，4-30秒，720p，不卡脸，支持全比例。」
// 上游按次 ¥5.5/次，本站对外 **¥7.00/次**（用户 2026-12-02 口径「定价 7 元一条」）。
//
// 与 T3-seedance-2.5 的差异：
//   - 上游价不同（5.5 vs 3.8），是**独立商品**，不是别名；
//   - T3 上游只支持 16:9 / 9:16 / 1:1，T5 上游写明「支持全比例」。
//
// 相同部分：只出 720p、4–30 秒、30 图 / 10 视频 / 10 音频。
// 只有一档价 → 不进分辨率档/按秒集合，按 ModelPrice 一口价扣费。

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestT5Capabilities(t *testing.T) {
	caps := capabilityFor(T5Seedance25Model)

	assert.Equal(t, []string{"720p"}, caps.Resolutions,
		"T5 上游只支持 720p，480p/1080p 必须走不了")
	assert.Equal(t, "720p", caps.defaultResolution(),
		"未指定分辨率时必须显式下发 720p（不能落回别的档位）")
	assert.Empty(t, caps.SizeRatios,
		"只有一档、按次一口价：不得配 SizeRatios（否则按次价被乘倍率）")
	assert.Equal(t, 30, caps.MaxImages)
	assert.Equal(t, 10, caps.MaxVideos)
	assert.Equal(t, 10, caps.MaxAudios)
	assert.Equal(t, 4, caps.MinSeconds)
	assert.Equal(t, 30, caps.MaxSeconds)
}

// T5 的计价类别必须与 T3/T1 一致：固定按次，不乘档位、不按秒。
func TestT5BillingCategory(t *testing.T) {
	require.True(t, megabyaiUnifiedContractModels[T5Seedance25Model],
		"T5 走上游统一参数契约")
	require.False(t, megabyaiResolutionTierModels[T5Seedance25Model],
		"T5 只有一档，不能按分辨率档再乘倍率")
	require.False(t, megabyaiPerSecondModels[T5Seedance25Model],
		"T5 按条计费，不能按秒计价")
	require.Equal(t, T5Seedance25Model, megabyaiUpstreamModels[T5Seedance25Model],
		"对外名与上游名一致，兜底表也不能把它映射成别的商品")
}

// T5 与 T3/T1 是三个独立商品，价格不同，任何一方都不能被另一方顶掉。
func TestT5AndT3AndT1AreDistinctProducts(t *testing.T) {
	require.NotEqual(t, T5Seedance25Model, T3Seedance25Model)
	require.NotEqual(t, T5Seedance25Model, T1Seedance25Model)
	require.NotEqual(t, megabyaiUpstreamModels[T5Seedance25Model],
		megabyaiUpstreamModels[T3Seedance25Model],
		"T5 与 T3 是不同的上游商品，不能互为别名")

	listed := map[string]bool{}
	for _, model := range (&TaskAdaptor{}).GetModelList() {
		listed[model] = true
	}
	assert.True(t, listed[T5Seedance25Model], "T5 必须在渠道模型清单里")
	assert.True(t, listed[T3Seedance25Model], "T3 不能被新模型挤出清单")
	assert.True(t, listed[T1Seedance25Model], "T1 不能被新模型挤出清单")
}

func TestT5ResolutionWhitelist(t *testing.T) {
	caps := capabilityFor(T5Seedance25Model)

	for _, ok := range []string{"720p", "720P", "720"} {
		resolution, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: ok}, caps)
		require.NoError(t, err, "分辨率 %q 应通过", ok)
		assert.Contains(t, caps.Resolutions, resolution)
	}

	for _, bad := range []string{"480p", "1080p"} {
		_, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: bad}, caps)
		require.Error(t, err, "T5 只有 720p，%s 必须显式 400 而不是静默改档", bad)
		assert.Contains(t, err.Error(), bad)
	}
}

func TestT5DurationRange(t *testing.T) {
	caps := capabilityFor(T5Seedance25Model)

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

// 对外名与上游名一致：没有 mapping 时也不能回落成 wan-3.0（否则按 wan-3.0 的档位/计价走）。
func TestT5UpstreamModelIsItself(t *testing.T) {
	info := &relaycommon.RelayInfo{OriginModelName: T5Seedance25Model}
	require.Equal(t, T5Seedance25Model, resolveMegabyaiUpstreamModel(info))
}

// T5 上游写明「支持全比例」，而客户常用 size 写法（2560x1080）表达 21:9。
// size→ratio 的候选表必须能把 21:9 归一出来，否则会落成 adaptive
// —— 一个上游没描述的值（2026-12-02 补的候选，见 wan30.go ratioFromWan30Size）。
func TestT5SizeToRatioCovers21x9(t *testing.T) {
	cases := []struct {
		size  string
		ratio string
	}{
		{"2560x1080", "21:9"},
		{"3440x1440", "21:9"},
		{"1920x1080", "16:9"},
		{"1080x1920", "9:16"},
		{"1440x1080", "4:3"},
		{"1080x1440", "3:4"},
		{"1024x1024", "1:1"},
	}
	for _, tc := range cases {
		t.Run(tc.size, func(t *testing.T) {
			resolved, ok := ratioFromWan30Size(tc.size)
			require.True(t, ok, "size %q 应能解析", tc.size)
			assert.Equal(t, tc.ratio, resolved)
		})
	}

	// 明显不是常见画幅（比如 1000x300）仍然落 adaptive，不硬凑成最近的档
	resolved, ok := ratioFromWan30Size("1000x300")
	require.True(t, ok)
	assert.Equal(t, "adaptive", resolved)
}
