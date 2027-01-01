package kemeitv

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// kling-4.5-preview（2027-01-01 接入）：对外定价 480P ¥0.3/秒、1080P ¥1/秒（按秒 + 分辨率档）。
// 基准价（ModelPrice = 0.3/7.3 USD）× ratio 必须精确等于对外各档秒价。
func TestKlingPreviewPricingRatio(t *testing.T) {
	assert.Equal(t, "kling-4-5-preview", upstreamModelFor(KlingPreviewModel))
	assert.Equal(t, "kling-4-5-preview", upstreamModelFor("kling-4.5-preview"))
	// 1080P 绝对价 ¥1：ratio = 1.0 / (0.3/7.3 × 7.3) = 1/0.3。
	ratio := resolutionRatioForModel(KlingPreviewModel, resolution1080P)
	require.Greater(t, ratio, 0.0)
	assert.InDelta(t, ratio*(0.3/7.3)*7.3, 1.0, 1e-9, "kling 1080P 绝对价")
	// 480P 走标准倍率 1.0（基准档）。
	assert.Equal(t, 1.0, resolutionRatioForModel(KlingPreviewModel, resolution480P))
}

// ModelList 必须暴露公开名。
func TestKlingPreviewInModelList(t *testing.T) {
	found := false
	for _, m := range ModelList {
		if m == KlingPreviewModel {
			found = true
		}
	}
	assert.True(t, found)
}

// 时长口径：kling 4–45 秒（4 秒合法、3 秒/46 秒 400）；wan3 口径不受影响（5–30）。
func TestKlingPreviewDurationBounds(t *testing.T) {
	for _, seconds := range []int{4, 5, 45} {
		got, err := resolveDurationFor(KlingPreviewModel, relaycommon.TaskSubmitReq{Duration: seconds})
		require.NoError(t, err, "seconds=%d", seconds)
		assert.Equal(t, seconds, got)
	}
	for _, seconds := range []int{3, 46} {
		_, err := resolveDurationFor(KlingPreviewModel, relaycommon.TaskSubmitReq{Duration: seconds})
		require.Error(t, err, "seconds=%d", seconds)
	}
	// wan3 口径不回归：4 秒仍然 400（wan3 下限 5）。
	_, err := resolveDurationFor(ModelNameTJ, relaycommon.TaskSubmitReq{Duration: 4})
	assert.Error(t, err)
	got, err := resolveDurationFor(ModelNameTJ, relaycommon.TaskSubmitReq{Duration: 30})
	assert.NoError(t, err)
	assert.Equal(t, 30, got)
}

// 分辨率口径：kling 只有 480P / 1080P，720P 必须 400（不静默改档计费）；
// 缺省 480P。wan3 口径不回归（三档、缺省 720P）。
func TestKlingPreviewResolutionBounds(t *testing.T) {
	for _, res := range []string{"480p", "480P", "1080p", "1080P"} {
		got, err := resolveResolutionFor(KlingPreviewModel, relaycommon.TaskSubmitReq{Resolution: res})
		require.NoError(t, err, "res=%s", res)
		assert.Equal(t, normalizeResolution(res), got)
	}
	_, err := resolveResolutionFor(KlingPreviewModel, relaycommon.TaskSubmitReq{Resolution: "720p"})
	assert.Error(t, err)
	got, err := resolveResolutionFor(KlingPreviewModel, relaycommon.TaskSubmitReq{})
	assert.NoError(t, err)
	assert.Equal(t, resolution480P, got)
	// wan3 口径不回归。
	got, err = resolveResolutionFor(ModelNameTJ, relaycommon.TaskSubmitReq{Resolution: "720p"})
	assert.NoError(t, err)
	assert.Equal(t, resolution720P, got)
	got, err = resolveResolutionFor(ModelNameTJ, relaycommon.TaskSubmitReq{})
	assert.NoError(t, err)
	assert.Equal(t, resolution720P, got)
}

// 素材门控：只收参考图（≤9）；参考视频/音频/文件/链接一律 400。
func TestKlingPreviewMediaGate(t *testing.T) {
	err := validateKlingMedia(&mediaBundle{Videos: []mediaItem{{URL: "https://example.com/a.mp4", Role: roleReferenceVideo}}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reference videos")

	err = validateKlingMedia(&mediaBundle{Audios: []mediaItem{{URL: "https://example.com/a.mp3", Role: roleReferenceAudio}}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reference audios")

	err = validateKlingMedia(&mediaBundle{Files: []mediaItem{{URL: "https://example.com/a.pdf", Role: roleFile}}})
	assert.Error(t, err)

	images := make([]mediaItem, 0, 10)
	for i := 0; i < 10; i++ {
		images = append(images, mediaItem{URL: "https://example.com/img.jpg", Role: roleReferenceImage})
	}
	err = validateKlingMedia(&mediaBundle{Images: images})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reference images")

	// 9 张合法；首尾帧场景也不超限。
	okImages := images[:9]
	assert.NoError(t, validateKlingMedia(&mediaBundle{Images: okImages}))
	assert.NoError(t, validateKlingMedia(&mediaBundle{
		Images: []mediaItem{
			{URL: "https://example.com/first.jpg", Role: roleFirstFrame},
			{URL: "https://example.com/last.jpg", Role: roleLastFrame},
		},
	}))
}
