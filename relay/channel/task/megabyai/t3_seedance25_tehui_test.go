package megabyai

// T3-seedance-2.5-特惠 契约（2026-12-05 用户改名）。
//
// 需求原话：「T3-seedance-2.5-特惠 我把这个模型名称改了 …… 新名+旧名双挂」，
// 并确认新名「打到 T3-seedance-2.5-flash」、三个名字都对外可用。
//
// 这里锁三件最容易漂的事：
//  1. 新名必须显式映射到 flash（漏了会把中文名原样发给上游 → 404）；
//  2. 能力必须跟 flash 一致（10/5/5），不能照抄母本 30/10/10；
//  3. 新名**不能**进 T3/T5 改派判定，否则开关一开就被改派到漫屋，语义冲突。

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestT3Seedance25Tehui_上游必须落到flash(t *testing.T) {
	require.True(t, megabyaiUnifiedContractModels[T3Seedance25TehuiModel],
		"新名必须走统一参数契约，否则退回 Sora 透传，size/seconds/参考图全被忽略")

	require.Equal(t, T3Seedance25FlashModel, megabyaiUpstreamModels[T3Seedance25TehuiModel],
		"新名是对外壳，上游没有同名商品，必须映射到 flash")
}

func TestT3Seedance25Tehui_能力与flash完全一致(t *testing.T) {
	tehui := capabilityFor(T3Seedance25TehuiModel)
	flash := capabilityFor(T3Seedance25FlashModel)

	require.Equal(t, flash.MaxImages, tehui.MaxImages)
	require.Equal(t, flash.MaxVideos, tehui.MaxVideos)
	require.Equal(t, flash.MaxAudios, tehui.MaxAudios)
	require.Equal(t, flash.MinSeconds, tehui.MinSeconds)
	require.Equal(t, flash.MaxSeconds, tehui.MaxSeconds)
	require.Equal(t, flash.Resolutions, tehui.Resolutions)
	require.Equal(t, flash.DefaultResolution, tehui.DefaultResolution)

	// 精确值：上游 flash 目录原文 10 图 / 5 视频 / 5 音频，720p、4–30 秒。
	require.Equal(t, 10, tehui.MaxImages)
	require.Equal(t, 5, tehui.MaxVideos)
	require.Equal(t, 5, tehui.MaxAudios)
	require.Equal(t, 4, tehui.MinSeconds)
	require.Equal(t, 30, tehui.MaxSeconds)
	require.Equal(t, []string{"720p"}, tehui.Resolutions)
}

func TestT3Seedance25Tehui_不进分辨率档也不按秒(t *testing.T) {
	require.False(t, megabyaiResolutionTierModels[T3Seedance25TehuiModel],
		"固定按次一口价，进档位集合会被再乘一次 SizeRatios")
	require.False(t, megabyaiPerSecondModels[T3Seedance25TehuiModel],
		"按次计价，进按秒集合会把 ¥4.8/条 乘成按秒价")
}

func TestT3Seedance25Tehui_三个名字都落到同一个flash档(t *testing.T) {
	// 双挂的全部前提：旧名、新壳、flash 名都下发到上游同一个可用商品。
	// 旧名不再是恒等映射（母本 409），这是 2026-12-05 的有意变更。
	for _, name := range []string{
		T3Seedance25Model,
		T3Seedance25TehuiModel,
		T3Seedance25FlashModel,
	} {
		require.Equal(t, T3Seedance25FlashModel, megabyaiUpstreamModels[name],
			"模型 %s 必须落到 flash", name)
	}
}

func TestT3Seedance25_旧名能力收窄到flash上限(t *testing.T) {
	// 旧名既然执行 flash，素材上限就必须跟 flash 一致，否则超额素材会被上游拒单。
	old := capabilityFor(T3Seedance25Model)
	require.Equal(t, 10, old.MaxImages)
	require.Equal(t, 5, old.MaxVideos)
	require.Equal(t, 5, old.MaxAudios)
}
