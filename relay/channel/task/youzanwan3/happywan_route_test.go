package youzanwan3

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// happywan 成本分流的判据测试（2026-12-18）。
//
// 全部离线：不发起真实生成，也不探测素材 —— 这里只验「准入判据 / 参数固化 /
// 兜底重提判类」这三件事，它们都是纯函数。

// 三档模型的参数面必须与上游文档一致，且 orbi / z-prime 的「不接受参考音频」
// 与「画幅白名单」这两条准入依据也要钉死。
func TestHappyWanRouteProfileFor(t *testing.T) {
	legacy, ok := HappyWanRouteProfileFor(happyWanModel)
	require.True(t, ok)
	assert.Equal(t, 2, legacy.MinDuration, "旧 happywan 下界 2 秒")
	assert.Equal(t, 15, legacy.DefaultDuration)
	assert.Equal(t, "720P", legacy.DefaultResolution)
	assert.Equal(t, "adaptive", legacy.DefaultRatio)
	assert.True(t, legacy.AcceptsReferenceAudio)
	assert.Equal(t, 10, legacy.MaxVideos)

	prime, ok := HappyWanRouteProfileFor(happyWanPrimeModel)
	require.True(t, ok)
	assert.Equal(t, 2, prime.MinDuration)
	assert.Equal(t, 15, prime.DefaultDuration)

	orbi, ok := HappyWanRouteProfileFor(happyWanOrbiModel)
	require.True(t, ok)
	assert.Equal(t, 10, orbi.MinDuration, "orbi 下界 10 秒")
	assert.Equal(t, 10, orbi.DefaultDuration)
	assert.Equal(t, 45, orbi.MaxDuration)
	assert.Equal(t, "480P", orbi.DefaultResolution)
	assert.Equal(t, 1, orbi.MaxVideos, "orbi 只收 1 段参考视频")
	assert.Equal(t, 61, orbi.MaxTotalMedia)
	assert.False(t, orbi.AcceptsReferenceAudio, "路由层不分流带参考音频的请求")
	assert.True(t, orbi.HasRatio("adaptive"), "orbi 支持 adaptive")
	assert.True(t, orbi.HasRatio("21:9"))

	zPrime, ok := HappyWanRouteProfileFor(zHappyWanPrimeModel)
	require.True(t, ok)
	assert.Equal(t, 5, zPrime.MinDuration, "z-prime 下界 5 秒")
	assert.Equal(t, 5, zPrime.DefaultDuration)
	assert.Equal(t, "720P", zPrime.DefaultResolution)
	assert.False(t, zPrime.HasRatio("adaptive"), "z-prime 不支持 adaptive")
	assert.False(t, zPrime.HasRatio("4:3"))
	assert.True(t, zPrime.AcceptsReferenceAudio)

	_, ok = HappyWanRouteProfileFor("wan3.0-video")
	assert.False(t, ok, "别的模型不进 happywan 族的分流判据")
}

// 源模型口径的三个显式参数：缺省必须与源链路本来会下发的一致。
func TestHappyWanEffectiveParams(t *testing.T) {
	// 什么都不传：15 秒 / 720P / adaptive（源链路本会下发的值）。
	seconds, resolution, ratio, ok := HappyWanEffectiveParams(relaycommon.TaskSubmitReq{Model: happyWanModel})
	require.True(t, ok)
	assert.Equal(t, 15, seconds)
	assert.Equal(t, "720P", resolution)
	assert.Equal(t, "adaptive", ratio)

	// 显式值原样保留。
	seconds, resolution, ratio, ok = HappyWanEffectiveParams(relaycommon.TaskSubmitReq{
		Model:      happyWanModel,
		Duration:   20,
		Resolution: "1080P",
		Size:       "16:9",
	})
	require.True(t, ok)
	assert.Equal(t, 20, seconds)
	assert.Equal(t, "1080P", resolution)
	assert.Equal(t, "16:9", ratio)

	// seconds 是字符串也能接（Sora 协议写法）。
	seconds, _, _, ok = HappyWanEffectiveParams(relaycommon.TaskSubmitReq{
		Model:   happyWanModel,
		Seconds: "25",
	})
	require.True(t, ok)
	assert.Equal(t, 25, seconds)

	// 非法时长：ok=false，路由层不替它决定（交给源 adaptor fail-loud）。
	_, _, _, ok = HappyWanEffectiveParams(relaycommon.TaskSubmitReq{
		Model:   happyWanModel,
		Seconds: "abc",
	})
	assert.False(t, ok)
}

// 准入矩阵：这些形态必须「不满足」，留在常驻模型。
func TestValidateHappyWanRouteTargetRejects(t *testing.T) {
	img := func() []relaycommon.TaskMedia {
		return []relaycommon.TaskMedia{{Type: "reference_image", URL: "https://example.com/a.jpg"}}
	}

	cases := []struct {
		name   string
		req    relaycommon.TaskSubmitReq
		target string
	}{
		{
			name:   "orbi 时长低于 10 秒",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 5},
			target: happyWanOrbiModel,
		},
		{
			name:   "orbi 时长超过 45 秒",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 46},
			target: happyWanOrbiModel,
		},
		{
			name: "带参考音频（单段时长无法预检）",
			req: relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 15, Media: []relaycommon.TaskMedia{
				{Type: "reference_image", URL: "https://example.com/a.jpg"},
				{Type: "reference_audio", URL: "https://example.com/a.mp3"},
			}},
			target: happyWanOrbiModel,
		},
		{
			name: "orbi 参考视频超过 1 段",
			req: relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 15, Media: []relaycommon.TaskMedia{
				{Type: "reference_video", URL: "https://example.com/a.mp4"},
				{Type: "reference_video", URL: "https://example.com/b.mp4"},
			}},
			target: happyWanOrbiModel,
		},
		{
			name:   "z-prime 画幅 4:3 不在白名单",
			req:    relaycommon.TaskSubmitReq{Model: happyWanPrimeModel, Duration: 15, Size: "4:3"},
			target: zHappyWanPrimeModel,
		},
		{
			name:   "z-prime 客户没传画幅（源缺省 adaptive 不被支持）",
			req:    relaycommon.TaskSubmitReq{Model: happyWanPrimeModel, Duration: 15},
			target: zHappyWanPrimeModel,
		},
		{
			name:   "z-prime 时长低于 5 秒",
			req:    relaycommon.TaskSubmitReq{Model: happyWanPrimeModel, Duration: 4},
			target: zHappyWanPrimeModel,
		},
		{
			name:   "数据 URI 素材（目标链路只收公网地址）",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 15, Media: []relaycommon.TaskMedia{{Type: "reference_image", URL: "data:image/png;base64,AAAA"}}},
			target: happyWanOrbiModel,
		},
		{
			name:   "首尾帧（源链路本来就不支持，分流层也不放行到目标的无帧契约）",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 15, Media: []relaycommon.TaskMedia{{Type: "first_frame", URL: "https://example.com/a.jpg"}}},
			target: happyWanOrbiModel,
		},
		{
			name:   "非法时长字符串",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Seconds: "7.5"},
			target: happyWanOrbiModel,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Error(t, ValidateHappyWanRouteTarget(tc.req, tc.target))
		})
	}
	// 顺带确认 img() 构造的素材确实能通过（避免上面的用例因为素材格式误伤）。
	require.NoError(t, ValidateHappyWanRouteTarget(
		relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 15, Media: img()}, happyWanOrbiModel))
}

// 准入矩阵：这些形态必须「满足」，可以分流。
func TestValidateHappyWanRouteTargetAccepts(t *testing.T) {
	image := relaycommon.TaskMedia{Type: "reference_image", URL: "https://example.com/a.jpg"}
	cases := []struct {
		name   string
		req    relaycommon.TaskSubmitReq
		target string
	}{
		{
			name:   "orbi 恰好 10 秒",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 10},
			target: happyWanOrbiModel,
		},
		{
			name:   "orbi 45 秒 + 1080P",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 45, Resolution: "1080P"},
			target: happyWanOrbiModel,
		},
		{
			name:   "orbi 单段参考视频 + 参考图",
			req:    relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 15, Media: []relaycommon.TaskMedia{image, {Type: "reference_video", URL: "https://example.com/a.mp4"}}},
			target: happyWanOrbiModel,
		},
		{
			name:   "z-prime 显式 9:16 + 5 秒",
			req:    relaycommon.TaskSubmitReq{Model: happyWanPrimeModel, Duration: 5, Metadata: map[string]interface{}{"ratio": "9:16"}},
			target: zHappyWanPrimeModel,
		},
		{
			name:   "z-prime 参考音频（与源同口径，提交时再按 30 秒合计探测）",
			req:    relaycommon.TaskSubmitReq{Model: happyWanPrimeModel, Duration: 15, Size: "16:9", Media: []relaycommon.TaskMedia{{Type: "reference_audio", URL: "https://example.com/a.mp3"}}},
			target: zHappyWanPrimeModel,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, ValidateHappyWanRouteTarget(tc.req, tc.target))
		})
	}
}

// 兜底重提的判类：只有「确定性未受理」才允许换模型重提。
func TestIsDeterministicModelRejection(t *testing.T) {
	assetBody := []byte(`{"error":{"code":"asset_download_failed","message":"上游抓素材超时"}}`)
	noChannel := []byte(noAvailableChannelBody)

	assert.True(t, isDeterministicModelRejection(http.StatusServiceUnavailable, noChannel),
		"模型无可用渠道是确定性未受理")
	assert.True(t, isDeterministicModelRejection(http.StatusBadRequest, []byte(`{"error":{"code":"invalid_request","message":"unsupported resolution"}}`)),
		"400 参数被拒是确定性未受理")
	assert.True(t, isDeterministicModelRejection(http.StatusUnprocessableEntity, []byte(`{"error":{"message":"bad"}}`)))

	assert.False(t, isDeterministicModelRejection(http.StatusOK, []byte(`{"id":"video_1"}`)), "已受理")
	assert.False(t, isDeterministicModelRejection(http.StatusBadRequest, assetBody), "素材回源失败换模型也一样失败")
	assert.False(t, isDeterministicModelRejection(http.StatusGatewayTimeout, []byte(`gateway timeout`)), "504 可能已受理，盲重提会重复建单")
	assert.False(t, isDeterministicModelRejection(http.StatusInternalServerError, []byte(`{"error":"boom"}`)))
	assert.False(t, isDeterministicModelRejection(http.StatusRequestTimeout, []byte(`timeout`)))
	assert.False(t, isDeterministicModelRejection(http.StatusTooManyRequests, []byte(`{"error":"rate limit"}`)))
}

// 兜底报文改写：只动 model，其余字段逐字保留。
func TestFallbackRequestBody(t *testing.T) {
	body := []byte(`{"model":"happywan-orbi","prompt":"窗边","seconds":15,"resolution":"720P","ratio":"adaptive","media":[{"type":"reference_image","url":"https://example.com/a.jpg"}]}`)
	rewritten, ok := fallbackRequestBody(body, happyWanOrbiModel, happyWanModel)
	require.True(t, ok)
	var payload map[string]interface{}
	require.NoError(t, common.Unmarshal(rewritten, &payload))
	assert.Equal(t, happyWanModel, payload["model"])
	assert.Equal(t, "窗边", payload["prompt"])
	assert.Equal(t, float64(15), payload["seconds"])
	assert.Equal(t, "720P", payload["resolution"])
	assert.Equal(t, "adaptive", payload["ratio"], "源模型缺省画幅必须原样保留")
	require.Len(t, payload["media"], 1)

	// 报文里的 model 不是预期目标 → 不重提。
	_, ok = fallbackRequestBody(body, zHappyWanPrimeModel, happyWanModel)
	assert.False(t, ok)
	_, ok = fallbackRequestBody([]byte(`not json`), happyWanOrbiModel, happyWanModel)
	assert.False(t, ok)
}
