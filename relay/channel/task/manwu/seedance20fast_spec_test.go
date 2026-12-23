package manwu

// seedance-2.0fast 的商品口径测试（2026-12-22 改名 + 收窄能力）。
//
// 该商品口径：4–15 秒、只卖 480p/720p（未指定显式下发 480p，1080p 本地 400）、
// 只收参考图（≤9 张）。豆包官网本身能吃 4–30 秒与 1080p，这些限制是**产品决定**，
// 必须在入口挡住 —— 静默降档/静默丢素材都是「钱按 A 收、货是 B」的错交付。

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedance20FastResolutionIsSoldAtTwoTiersOnly(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", "480p"},
		{"480p", "480p"},
		{"480P", "480p"},
		{"720p", "720p"},
		{"720P", "720p"},
	}
	for _, tc := range cases {
		body := `{"model":"seedance-2.0fast","prompt":"x","duration":5`
		if tc.raw != "" {
			body += fmt.Sprintf(`,"resolution":%q`, tc.raw)
		}
		body += `}`
		c, info, a := postVideoCtx(t, body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), "%q 应受理", tc.raw)
		req, err := getNormalizedRequest(c)
		require.NoError(t, err)
		assert.Equal(t, tc.want, req.Resolution, "%q 归一后", tc.raw)
	}

	// 1080p / 4k / 乱写 → 入口 400（不静默降档，不让客户为没生效的档位付费）。
	// 错误码两种：1080p 走本商品的档位门控（invalid_resolution），
	// 4k/2K 先在 kindDoubaoVideo 的通用档位检查被拒（invalid_request）。
	for _, raw := range []string{"1080p", "1080P", "4k", "2K"} {
		c, info, a := postVideoCtx(t, fmt.Sprintf(`{"model":"seedance-2.0fast","prompt":"x","duration":5,"resolution":%q}`, raw))
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, "%q 应被拒", raw)
		assert.Contains(t, []string{"invalid_resolution", "invalid_request"}, taskErr.Code, "%q", raw)
	}
}

func TestSeedance20FastSendsExplicitResolutionToUpstream(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0fast","prompt":"x","duration":5}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	vp, _ := payload["videoParams"].(map[string]any)
	// 未指定也要显式下发 480p：留空会让官网自己选高档，我们却只按 480p 收费。
	assert.Equal(t, "480p", vp["resolution"])
	assert.Equal(t, doubaoUpstreamModel20Fast, vp["model"], "上游真名不变（只有公开名改了）")
}

func TestSeedance20FastRejectsReferenceVideoAndAudio(t *testing.T) {
	bodies := []string{
		`{"model":"seedance-2.0fast","prompt":"x","duration":5,"video":"https://cdn.example.com/v.mp4"}`,
		`{"model":"seedance-2.0fast","prompt":"x","duration":5,"videos":["https://cdn.example.com/v.mp4"]}`,
		`{"model":"seedance-2.0fast","prompt":"x","duration":5,"audio":"https://cdn.example.com/a.mp3"}`,
		`{"model":"seedance-2.0fast","prompt":"x","duration":5,"audios":["https://cdn.example.com/a.mp3"]}`,
		`{"model":"seedance-2.0fast","prompt":"x","duration":5,"media":[{"type":"reference_video","url":"https://cdn.example.com/v.mp4"}]}`,
		`{"model":"seedance-2.0fast","prompt":"x","duration":5,"metadata":{"input":{"media":[{"type":"reference_audio","url":"https://cdn.example.com/a.mp3"}]}}}`,
	}
	for _, body := range bodies {
		c, info, a := postVideoCtx(t, body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, body)
		assert.Equal(t, "invalid_input_reference", taskErr.Code, body)
	}
}

func TestSeedance20FastKeepsNineImageLimit(t *testing.T) {
	images := make([]string, 0, 9)
	for i := 0; i < 9; i++ {
		images = append(images, fmt.Sprintf(`"https://cdn.example.com/%d.png"`, i))
	}
	body := fmt.Sprintf(`{"model":"seedance-2.0fast","prompt":"x","duration":5,"images":[%s]}`, strings.Join(images, ","))
	c, info, a := postVideoCtx(t, body)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info), "9 张参考图必须受理")

	images = append(images, `"https://cdn.example.com/9.png"`)
	body = fmt.Sprintf(`{"model":"seedance-2.0fast","prompt":"x","duration":5,"images":[%s]}`, strings.Join(images, ","))
	c, info, a = postVideoCtx(t, body)
	require.NotNil(t, a.ValidateRequestAndSetAction(c, info), "第 10 张必须被拒（上限 9）")
}

// 标准版（seedance-2-0）：2026-12-22 起也是 480p/720p 两档、¥0.13 / ¥0.25。
func TestSeedance20StdSellsTwoTiersAndBillsByResolution(t *testing.T) {
	for _, tc := range []struct {
		body     string
		seconds  float64
		size     float64
		resolves string
	}{
		{`{"model":"seedance-2-0","prompt":"x","duration":5}`, 5, 1, "480p"},
		{`{"model":"seedance-2-0","prompt":"x","duration":5,"resolution":"480p"}`, 5, 1, "480p"},
		{`{"model":"seedance-2-0","prompt":"x","duration":5,"resolution":"720p"}`, 5, 0.25 / 0.13, "720p"},
	} {
		c, info, a := postVideoCtx(t, tc.body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), tc.body)
		req, err := getNormalizedRequest(c)
		require.NoError(t, err)
		assert.Equal(t, tc.resolves, req.Resolution, tc.body)
		billing := a.EstimateBilling(c, info)
		require.NotNil(t, billing, tc.body)
		assert.InDelta(t, tc.seconds, billing["seconds"], 1e-9, tc.body)
		assert.InDelta(t, tc.size, billing["size"], 1e-9, tc.body)
	}

	// 1080p 本地 400（不静默降档）。
	c, info, a := postVideoCtx(t, `{"model":"seedance-2-0","prompt":"x","duration":5,"resolution":"1080p"}`)
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_resolution", taskErr.Code)
}

// 标准版同样只收参考图（兜底目标 seedance-2.0-m1 收视频，但计费口径不同，
// 统一按图片卖）。
func TestSeedance20StdRejectsReferenceVideo(t *testing.T) {
	c, info, a := postVideoCtx(t,
		`{"model":"seedance-2-0","prompt":"x","duration":5,"videos":["https://cdn.example.com/v.mp4"]}`)
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_input_reference", taskErr.Code)
}

// 标准版（seedance-2-0）同样只许 9 张参考图：官网 Video 档上限 9（第 10 张会被静默
// 丢弃），且兜底目标 seedance-2.0-m1 也只收 9 张。
func TestSeedance20StdKeepsNineImageLimit(t *testing.T) {
	images := make([]string, 0, 9)
	for i := 0; i < 9; i++ {
		images = append(images, fmt.Sprintf(`"https://cdn.example.com/%d.png"`, i))
	}
	body := fmt.Sprintf(`{"model":"seedance-2-0","prompt":"x","duration":5,"images":[%s]}`, strings.Join(images, ","))
	c, info, a := postVideoCtx(t, body)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info), "9 张参考图必须受理")

	images = append(images, `"https://cdn.example.com/9.png"`)
	body = fmt.Sprintf(`{"model":"seedance-2-0","prompt":"x","duration":5,"images":[%s]}`, strings.Join(images, ","))
	c, info, a = postVideoCtx(t, body)
	require.NotNil(t, a.ValidateRequestAndSetAction(c, info), "第 10 张必须被拒（上限 9）")
}
