package megabyai

// ════════════════════════════════════════════════════════════════════════════
// T1-seedance-2.6-flash（2026-12-20 接入 MegaAI）的能力契约
// ════════════════════════════════════════════════════════════════════════════
//
// 上游目录原文（/api/pricing）：「仅支持 720p，时长 4–30 秒，按条计费。
// 支持文生视频、首帧、首尾帧和图音参考，最多 10 张图片、5 段音频。
// 不支持参考视频、视频编辑和延长。支持 16:9、9:16、4:3、3:4、1:1、21:9。」
//
// 本站对外 ¥4.00/次（用户 2026-12-20 口径「定价 4 块一条」）。
//
// ⚠️ 它与 T1-seedance-2.5-720 / T3-seedance-2.5-flash 都是**独立商品**（不是别名）：
// 能力表各自一份，不能互相映射；按次一口价、只有 720p 一档。

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestT1Seedance26Capabilities(t *testing.T) {
	caps := capabilityFor(T1Seedance26FlashModel)

	assert.Equal(t, []string{"720p"}, caps.Resolutions,
		"上游只支持 720p，480p/1080p 必须走不了")
	assert.Equal(t, "720p", caps.defaultResolution(),
		"未指定分辨率时必须显式下发 720p（不能落回 wan-3.0 的 480p）")
	assert.Empty(t, caps.SizeRatios,
		"只有一档、按次一口价：不得配 SizeRatios（否则按次价被乘倍率）")
	assert.True(t, caps.ForbidReferenceVideo,
		"上游写明不支持参考视频，必须本地 fail-loud")
	assert.Equal(t, 10, caps.MaxImages)
	assert.Equal(t, 0, caps.MaxVideos)
	assert.Equal(t, 5, caps.MaxAudios)
	assert.Equal(t, 4, caps.MinSeconds)
	assert.Equal(t, 30, caps.MaxSeconds)
}

// 计价类别：按次一口价、不走分辨率档/按秒集合、上游名恒等。
func TestT1Seedance26BillingCategory(t *testing.T) {
	require.True(t, megabyaiUnifiedContractModels[T1Seedance26FlashModel],
		"必须走上游统一参数契约，否则参考图/分辨率/时长不会被翻译")
	require.False(t, megabyaiResolutionTierModels[T1Seedance26FlashModel],
		"只有一档，不能按分辨率档再乘倍率")
	require.False(t, megabyaiPerSecondModels[T1Seedance26FlashModel],
		"按条计费，不能按秒计价")
	require.Equal(t, T1Seedance26FlashModel, megabyaiUpstreamModels[T1Seedance26FlashModel],
		"对外名与上游名一致，兜底表也不能把它映射成别的商品")
	require.True(t, constant.IsTaskPerCallModel(T1Seedance26FlashModel),
		"必须登记到按次一口价名单")
	require.Nil(t, (&TaskAdaptor{}).EstimateBilling(nil, &relaycommon.RelayInfo{OriginModelName: T1Seedance26FlashModel}),
		"按次一口价：EstimateBilling 必须返回 nil，不乘 size/seconds")
}

func TestT1Seedance26ListedAndDistinct(t *testing.T) {
	listed := map[string]bool{}
	for _, model := range (&TaskAdaptor{}).GetModelList() {
		listed[model] = true
	}
	assert.True(t, listed[T1Seedance26FlashModel], "新模型必须在渠道模型清单里")
	assert.True(t, listed[T1Seedance25Model], "T1 2.5 不能被新模型挤出清单")
	assert.True(t, listed[T3Seedance25FlashModel], "T3 不能被新模型挤出清单")
	assert.NotEqual(t, megabyaiUpstreamModels[T1Seedance26FlashModel],
		megabyaiUpstreamModels[T1Seedance25Model],
		"T1 2.6 与 T1 2.5 是不同上游商品，不能互为别名")
}

func TestT1Seedance26ResolutionWhitelist(t *testing.T) {
	caps := capabilityFor(T1Seedance26FlashModel)

	for _, ok := range []string{"720p", "720P", "720"} {
		resolution, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: ok}, caps)
		require.NoError(t, err, "分辨率 %q 应通过", ok)
		assert.Contains(t, caps.Resolutions, resolution)
	}
	for _, bad := range []string{"480p", "1080p"} {
		_, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: bad}, caps)
		require.Error(t, err, "只有 720p，%s 必须显式 400 而不是静默改档", bad)
		assert.Contains(t, err.Error(), bad)
	}
}

func TestT1Seedance26DurationRange(t *testing.T) {
	caps := capabilityFor(T1Seedance26FlashModel)

	for _, seconds := range []int{4, 15, 30} {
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

// 素材门控：图 ≤10、音 ≤5、参考视频一律拒（上游不支持）。
func TestT1Seedance26MediaLimits(t *testing.T) {
	caps := capabilityFor(T1Seedance26FlashModel)

	images := make([]string, 10)
	for i := range images {
		images[i] = "https://example.com/a.jpg"
	}
	audios := make([]string, 5)
	for i := range audios {
		audios[i] = "https://example.com/a.mp3"
	}
	okReq := relaycommon.TaskSubmitReq{Images: images, Audios: audios}
	gotImages, gotVideos, gotAudios, err := buildMegabyaiMedia(okReq, caps)
	require.NoError(t, err, "10 图 + 5 音应在上限内")
	assert.Len(t, gotImages, 10)
	assert.Empty(t, gotVideos)
	assert.Len(t, gotAudios, 5)

	tooManyImages := relaycommon.TaskSubmitReq{Images: append(append([]string{}, images...), "https://example.com/11.jpg")}
	_, _, _, err = buildMegabyaiMedia(tooManyImages, caps)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at most 10 reference images")

	tooManyAudios := relaycommon.TaskSubmitReq{Audios: append(append([]string{}, audios...), "https://example.com/6.mp3")}
	_, _, _, err = buildMegabyaiMedia(tooManyAudios, caps)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at most 5 reference audios")

	videoReq := relaycommon.TaskSubmitReq{Videos: []string{"https://example.com/v.mp4"}}
	_, _, _, err = buildMegabyaiMedia(videoReq, caps)
	require.Error(t, err, "不支持参考视频：必须本地 400，不能放行等上游拒单")
	assert.Contains(t, err.Error(), "does not accept reference videos")
}

func TestT1Seedance26DefaultPrice(t *testing.T) {
	prices := ratio_setting.GetDefaultModelPriceMap()
	price, ok := prices[T1Seedance26FlashModel]
	require.True(t, ok, "defaultModelPrice 必须有 T1-seedance-2.6-flash 的兜底价")
	assert.InDelta(t, 4.0/7.3, price, 1e-9, "兜底价应为 ¥4.00/次（按 USD2RMB 7.3 换算）")
}

// 防止以后有人漏登统一参数契约集合（漏登会退化成 Sora 透传，参数不翻译）。
func TestT1Seedance26UsesUnifiedContract(t *testing.T) {
	require.True(t, usesUnifiedContract(&relaycommon.RelayInfo{OriginModelName: T1Seedance26FlashModel}))
}
