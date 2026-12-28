package manwu

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TikTok Creative Studio 图片生成（2026-12-28 真机接入）：
//   - 公开名 tk-seedream-4.5，上游 tiktok-seedream-4-5；
//   - 只做文生图（0 参考素材），无比例/分辨率/时长控件；
//   - 官网一次固定出 4 张 → 按张计费 ¥0.2/张，张数上限 4。

func TestTikTokImageModelSpec(t *testing.T) {
	assert.Equal(t, "tk-seedream-4.5", ModelTikTokSeedream45)
	spec, ok := SpecFor(ModelTikTokSeedream45)
	require.True(t, ok, "tk-seedream-4.5 必须可路由")
	assert.Equal(t, PlatformIDTiktok, spec.PlatformID)
	assert.Equal(t, OutputModeImage, spec.OutputMode)
	assert.Equal(t, kindTikTokImage, spec.Kind)
	assert.Equal(t, "tiktok-seedream-4-5", spec.UpstreamModel)

	a := &TaskAdaptor{}
	assert.Contains(t, a.GetModelList(), ModelTikTokSeedream45)
}

func TestTikTokImageBuildsCorrectPayload(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"tk-seedream-4.5","prompt":"一只橘猫","n":2}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)

	assert.Equal(t, PlatformIDTiktok, payload["platformId"])
	assert.Equal(t, OutputModeImage, payload["outputMode"])
	_, hasVideoParams := payload["videoParams"]
	assert.False(t, hasVideoParams, "图片任务不得带 videoParams")
	_, hasInputs := payload["inputs"]
	assert.False(t, hasInputs, "文生图不得带 inputs")

	ip, ok := payload["imageParams"].(map[string]any)
	require.True(t, ok, "图片任务必须走 imageParams")
	assert.Equal(t, "tiktok-seedream-4-5", ip["imageModel"])
	assert.Equal(t, float64(2), ip["count"])
	_, hasRatio := ip["aspectRatio"]
	assert.False(t, hasRatio, "TikTok 图片没有比例控件，不得下发 aspectRatio")
}

func TestTikTokImageCountDrivesBillingMultiplier(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"tk-seedream-4.5","prompt":"猫","n":3}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	assert.Equal(t, map[string]float64{"n": 3}, a.EstimateBilling(c, info))

	c2, info2, a2 := postVideoCtx(t, `{"model":"tk-seedream-4.5","prompt":"猫","n":1}`)
	require.Nil(t, a2.ValidateRequestAndSetAction(c2, info2))
	assert.Nil(t, a2.EstimateBilling(c2, info2))
}

func TestTikTokImageCountCapIsFour(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"tk-seedream-4.5","prompt":"猫","n":4}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, 4, req.Count)

	c2, info2, a2 := postVideoCtx(t, `{"model":"tk-seedream-4.5","prompt":"猫","n":5}`)
	taskErr := a2.ValidateRequestAndSetAction(c2, info2)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_count", taskErr.Code)
}

func TestTikTokImageRejectsUnsupportedParamsAndInputs(t *testing.T) {
	cases := []struct {
		name string
		body string
		code string
	}{
		{"missing prompt", `{"model":"tk-seedream-4.5"}`, "invalid_request"},
		{"count above cap", `{"model":"tk-seedream-4.5","prompt":"猫","n":5}`, "invalid_count"},
		{"count below one", `{"model":"tk-seedream-4.5","prompt":"猫","n":0}`, "invalid_count"},
		{"ratio on tiktok image", `{"model":"tk-seedream-4.5","prompt":"猫","ratio":"16:9"}`, "invalid_request"},
		{"aspect ratio on tiktok image", `{"model":"tk-seedream-4.5","prompt":"猫","aspect_ratio":"9:16"}`, "invalid_request"},
		{"resolution on tiktok image", `{"model":"tk-seedream-4.5","prompt":"猫","resolution":"2K"}`, "invalid_request"},
		{"seconds on tiktok image", `{"model":"tk-seedream-4.5","prompt":"猫","seconds":5}`, "invalid_request"},
		{"reference image rejected", `{"model":"tk-seedream-4.5","prompt":"猫","input_reference":["https://example.com/a.png"]}`, "invalid_input_reference"},
		{"reference video rejected", `{"model":"tk-seedream-4.5","prompt":"猫","videos":["https://example.com/a.mp4"]}`, "invalid_input_reference"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, info, a := postVideoCtx(t, tc.body)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, tc.name)
			assert.Equal(t, tc.code, taskErr.Code)
		})
	}
}
