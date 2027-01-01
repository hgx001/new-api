package megabyai

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// kling-4.5-preview（2027-01-01 接入）：480p ¥0.3/秒、1080p ¥1/秒（按秒 + 分辨率档）。
// 基准价（480P）× SizeRatios 必须精确等于对外各档秒价。
func TestKling45PreviewPricing(t *testing.T) {
	const usdCNY = 7.3
	baseUSD := 0.3 / usdCNY
	caps := capabilityFor(Kling45PreviewModel)
	assert.Equal(t, kling45Resolutions, caps.Resolutions)
	assert.Equal(t, "480p", caps.DefaultResolution)
	assert.Equal(t, 9, caps.MaxImages)
	assert.True(t, caps.ForbidReferenceVideo)
	assert.True(t, caps.ForbidReferenceAudio)
	assert.Equal(t, 0, caps.MaxVideos)
	assert.Equal(t, 0, caps.MaxAudios)
	assert.Equal(t, 4, caps.MinSeconds)
	assert.Equal(t, 45, caps.MaxSeconds)
	assert.True(t, megabyaiUnifiedContractModels[Kling45PreviewModel])
	assert.True(t, megabyaiPerSecondModels[Kling45PreviewModel])
	assert.False(t, megabyaiRefVideoSecondsBilledModels[Kling45PreviewModel])
	require.Contains(t, megabyaiUpstreamModels, Kling45PreviewModel)
	for res, want := range map[string]float64{"480p": 0.3, "1080p": 1.0} {
		assert.InDelta(t, want, caps.SizeRatios[res]*baseUSD*usdCNY, 1e-9, "kling %s", res)
	}
}

// ModelList 必须暴露公开名（广场/渠道模型列表来源）。
func TestKling45PreviewInModelList(t *testing.T) {
	found := false
	for _, m := range ModelList {
		if m == Kling45PreviewModel {
			found = true
		}
	}
	assert.True(t, found)
}

// 上游 SKU 按分辨率分开：480p → kling-4.5-480p、1080p → kling-4.5-1080p。
func TestKling45UpstreamSKU(t *testing.T) {
	assert.Equal(t, "kling-4.5-480p", kling45UpstreamModelFor("480p"))
	assert.Equal(t, "kling-4.5-1080p", kling45UpstreamModelFor("1080p"))
	// 未知档位兜底到最低价 SKU，绝不 panic。
	assert.Equal(t, "kling-4.5-480p", kling45UpstreamModelFor(""))
}

// 禁参考视频 / 音频：buildMegabyaiMedia 必须 fail-loud（上游建单即计费）。
func TestKling45ForbidReferenceMedia(t *testing.T) {
	caps := capabilityFor(Kling45PreviewModel)
	req := relaycommon.TaskSubmitReq{Videos: []string{"https://example.com/ref.mp4"}}
	_, _, _, err := buildMegabyaiMedia(req, caps)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reference videos")

	req2 := relaycommon.TaskSubmitReq{Audios: []string{"https://example.com/ref.mp3"}}
	_, _, _, err = buildMegabyaiMedia(req2, caps)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reference audios")
}
