package megabyai

// ════════════════════════════════════════════════════════════════════════════
// T3-seedance-2.5-flash（2026-12-04 接入 MegaAI）的能力契约
// ════════════════════════════════════════════════════════════════════════════
//
// 上游目录原文（/api/pricing）：「720p，时长 4–30 秒（默认 5 秒）；比例 16:9 / 9:16 /
// 1:1 / 4:3 / 3:4 / 21:9；分辨率 720p；参考素材：最多 10 张图、5 个视频、5 个音频。」
//
// 上游按次 ¥3.8/次，本站对外 ¥4.8/次（用户 2026-12-04 口径「价格和 T3-seedance-2.5 一致」）。
//
// ⚠️ 与 T3-seedance-2.5 **同上游、同价，但能力不同**：T3 收 30 图 / 10 视频 / 10 音频，
// flash 只收 10/5/5。不能共用一条能力表 —— 多放的素材会被上游拒单，客户付了钱拿不到片。
//
// ⚠️ 它必须进「统一参数契约」集合：不进的话 ValidateRequestAndSetAction / BuildRequestBody
// 会走 Sora 的原样透传，客户传的 size/seconds/images 不会被翻译成上游的
// resolution/duration/referenceImages，等于参考图丢失、档位语义不生效，而且**没有任何
// 本地能力门控**（1080p、31 秒都会直接发往上游）。

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestT3FlashCapabilities(t *testing.T) {
	caps := capabilityFor(T3Seedance25FlashModel)

	assert.Equal(t, []string{"720p"}, caps.Resolutions,
		"flash 上游只出 720p，480p/1080p 必须本地拒绝")
	assert.Equal(t, "720p", caps.defaultResolution(),
		"未指定分辨率时必须显式下发 720p（不能落回 wan-3.0 的 480p）")
	assert.Empty(t, caps.SizeRatios,
		"只有一档、按次一口价：不得配 SizeRatios（否则按次价被乘倍率）")
	// 与 T3 的 30/10/10 不同，这是 flash 自己的上游口径，不要照抄母本。
	assert.Equal(t, 10, caps.MaxImages)
	assert.Equal(t, 5, caps.MaxVideos)
	assert.Equal(t, 5, caps.MaxAudios)
	assert.Equal(t, 4, caps.MinSeconds)
	assert.Equal(t, 30, caps.MaxSeconds)
}

// 计费类别：固定按次、不乘档位/秒数，且必须走统一参数契约。
func TestT3FlashBillingCategory(t *testing.T) {
	require.True(t, megabyaiUnifiedContractModels[T3Seedance25FlashModel],
		"flash 必须走上游统一参数契约，否则参考图/分辨率/时长都不会被翻译")
	require.False(t, megabyaiResolutionTierModels[T3Seedance25FlashModel],
		"flash 只有一档，不能按分辨率档再乘倍率")
	require.False(t, megabyaiPerSecondModels[T3Seedance25FlashModel],
		"flash 按条计费，不能按秒计价")
	require.Equal(t, T3Seedance25FlashModel, megabyaiUpstreamModels[T3Seedance25FlashModel],
		"对外名与上游名一致，兜底表不能把它映射成母本 T3（那是另一个商品）")
}

// 与母本同价、上游曾是两个独立商品名；2026-12-05 起母本 409 长期不可用，
// 旧名也改成落 flash —— **对客仍是两个名字**（独立卡片/定价/权重），
// 但执行侧统一到唯一可用商品。
func TestT3FlashIsDistinctFromT3(t *testing.T) {
	require.NotEqual(t, T3Seedance25FlashModel, T3Seedance25Model,
		"对外仍是两个名字，不能合并成一个")

	require.Equal(t, T3Seedance25FlashModel, megabyaiUpstreamModels[T3Seedance25FlashModel],
		"flash 对外名即上游名")
	require.Equal(t, T3Seedance25FlashModel, megabyaiUpstreamModels[T3Seedance25Model],
		"旧名自 2026-12-05 起也落 flash（母本 409）；母本恢复时两处成对改回")

	listed := map[string]bool{}
	for _, model := range (&TaskAdaptor{}).GetModelList() {
		listed[model] = true
	}
	assert.True(t, listed[T3Seedance25FlashModel], "flash 必须在渠道模型清单里")
	assert.True(t, listed[T3Seedance25Model], "母本不能被新模型挤出清单")
}

func TestT3FlashResolutionWhitelist(t *testing.T) {
	caps := capabilityFor(T3Seedance25FlashModel)

	for _, ok := range []string{"720p", "720P", "720"} {
		resolution, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: ok}, caps)
		require.NoError(t, err, "分辨率 %q 应通过", ok)
		assert.Equal(t, "720p", resolution)
	}

	for _, bad := range []string{"480p", "1080p"} {
		_, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: bad}, caps)
		require.Error(t, err, "flash 只有 720p，%s 必须显式 400 而不是静默改档", bad)
		assert.Contains(t, err.Error(), bad)
	}
}

func TestT3FlashDurationRange(t *testing.T) {
	caps := capabilityFor(T3Seedance25FlashModel)

	for _, seconds := range []int{4, 5, 30} {
		duration, err := resolveMegabyaiDuration(relaycommon.TaskSubmitReq{Duration: seconds}, caps)
		require.NoError(t, err, "%d 秒应在 4–30 区间内", seconds)
		require.NotNil(t, duration)
		assert.Equal(t, seconds, *duration)
	}

	// 不给时长：按次计费，不矫成默认值，交给上游的 5 秒默认。
	duration, err := resolveMegabyaiDuration(relaycommon.TaskSubmitReq{}, caps)
	require.NoError(t, err)
	assert.Nil(t, duration)

	for _, seconds := range []int{1, 3, 31} {
		_, err := resolveMegabyaiDuration(relaycommon.TaskSubmitReq{Duration: seconds}, caps)
		require.Error(t, err, "%d 秒越界，必须 400", seconds)
		assert.Contains(t, err.Error(), "4-30")
	}
}

// 素材上限是 flash 与母本最容易被照抄错的地方：10/5/5，不是 30/10/10。
func TestT3FlashMediaLimits(t *testing.T) {
	caps := capabilityFor(T3Seedance25FlashModel)

	build := func(n int, kind string) relaycommon.TaskSubmitReq {
		items := make([]relaycommon.TaskMedia, 0, n)
		for i := 0; i < n; i++ {
			items = append(items, relaycommon.TaskMedia{Type: kind, URL: "https://e.com/" + itoaTest(i) + ".bin"})
		}
		return relaycommon.TaskSubmitReq{Media: items}
	}

	if _, _, _, err := buildMegabyaiMedia(build(10, "reference_image"), caps); err != nil {
		t.Fatalf("10 张参考图是上限，应通过: %v", err)
	}
	_, _, _, err := buildMegabyaiMedia(build(11, "reference_image"), caps)
	require.Error(t, err, "11 张参考图超出 flash 上限 10，必须 400")

	if _, _, _, err := buildMegabyaiMedia(build(5, "reference_video"), caps); err != nil {
		t.Fatalf("5 个参考视频是上限，应通过: %v", err)
	}
	_, _, _, err = buildMegabyaiMedia(build(6, "reference_video"), caps)
	require.Error(t, err, "6 个参考视频超出 flash 上限 5")

	_, _, _, err = buildMegabyaiMedia(build(6, "reference_audio"), caps)
	require.Error(t, err, "6 段参考音频超出 flash 上限 5")
}

// 对外名与上游名一致：没有任何 mapping 时也不能回落成 wan-3.0 或母本 T3。
func TestT3FlashUpstreamModelIsItself(t *testing.T) {
	info := &relaycommon.RelayInfo{OriginModelName: T3Seedance25FlashModel}
	require.Equal(t, T3Seedance25FlashModel, resolveMegabyaiUpstreamModel(info))
}

// 端到端：请求体必须被翻译成上游统一契约字段，而不是原样透传。
func TestT3FlashBuildsUnifiedContractBody(t *testing.T) {
	result := runChainWithModel(t,
		`{"model":"T3-seedance-2.5-flash","prompt":"p","resolution":"1080p"}`, T3Seedance25FlashModel, "")
	require.NotNil(t, result.taskErr, "1080p 必须被本地拦住")
	require.Equal(t, "invalid_resolution", result.taskErr.Code)

	ok := runChainWithModel(t,
		`{"model":"T3-seedance-2.5-flash","prompt":"p","duration":12}`, T3Seedance25FlashModel, "")
	require.Nil(t, ok.taskErr)
	require.Equal(t, "720p", ok.body["resolution"], "未指定分辨率时显式下发 720p")
	require.Equal(t, float64(12), ok.body["duration"])
	require.Equal(t, T3Seedance25FlashModel, ok.body["model"], "上游名原样下发")
}
