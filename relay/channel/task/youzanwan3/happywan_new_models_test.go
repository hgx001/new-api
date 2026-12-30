package youzanwan3

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// happywan-orbi / z-happywan-prime（2026-12-18 接入）的上游口径
//（上游 /api/pricing 2026-12-18 实查 + docs 动态专节）：
//
//	happywan-orbi    ：time 10–45（默认 10），默认 480P，画幅 7 档含 adaptive（默认 16:9），
//	                  参考 50 图 / 1 视频 / 10 音频（合计 61），支持首尾帧，按 output_seconds 计费；
//	                  上游成本 0.116 / 0.185 / 0.277 元/秒；2026-12-28 起非 prime
//	                  组统一到 happywan：0.18 / 0.31 / 0.57 元/秒。
//	z-happywan-prime：time 10–45（默认 10；上游文档写 5 秒，但实测 5 秒受理后异步判失败，
//	  见 constants.go zHappyWanPrimeMinDuration 的注释），默认 720P，画幅仅 16:9 / 9:16（默认 16:9），
//	                  参考 50 图 / 10 视频 / 10 音频（合计 70），不支持首尾帧，按 output_seconds 计费；
//	                  上游成本 0.156 / 0.234 / 0.351 元/秒；2026-12-28 起 prime
//	                  组统一到 happywan-prime：0.258 / 0.466 / 0.869 元/秒。

func TestHappyWanNewModelsRegistered(t *testing.T) {
	registered := make(map[string]bool, len(ModelList))
	for _, m := range ModelList {
		registered[m] = true
	}
	for _, model := range []string{happyWanOrbiModel, zHappyWanPrimeModel} {
		assert.True(t, registered[model], "%s 必须在 ModelList 里", model)
		upstream, err := upstreamModelFor(model)
		require.NoError(t, err)
		assert.Equal(t, model, upstream, "公开名 == 上游 ID")
		assert.False(t, constant.IsTaskPerCallModel(model),
			"%s 按秒 + 分辨率分档，不能进 TaskPerCallModels", model)
	}
	assert.True(t, isHappyWanModel(happyWanOrbiModel))
	assert.True(t, isHappyWanModel(zHappyWanPrimeModel))
	assert.False(t, isLegacyHappyWanModel(happyWanOrbiModel))
	assert.False(t, isLegacyHappyWanModel(zHappyWanPrimeModel))
}

func TestHappyWanNewModelsDefaultPrice(t *testing.T) {
	prices := ratio_setting.GetDefaultModelPriceMap()
	price, ok := prices[happyWanOrbiModel]
	require.True(t, ok)
	assert.InDelta(t, 0.18/7.3, price, 1e-12)

	price, ok = prices[zHappyWanPrimeModel]
	require.True(t, ok)
	assert.InDelta(t, 0.258/7.3, price, 1e-12)
}

func TestHappyWanNewModelsDuration(t *testing.T) {
	cases := []struct {
		name    string
		req     relaycommon.TaskSubmitReq
		want    int
		wantRej bool
	}{
		{name: "orbi 未传默认 10 秒", req: relaycommon.TaskSubmitReq{Model: happyWanOrbiModel}, want: 10},
		{name: "orbi 显式 10 秒合法（下界）", req: relaycommon.TaskSubmitReq{Model: happyWanOrbiModel, Duration: 10}, want: 10},
		{name: "orbi 显式 45 秒合法（上界）", req: relaycommon.TaskSubmitReq{Model: happyWanOrbiModel, Duration: 45}, want: 45},
		{name: "orbi 低于 10 秒 400", req: relaycommon.TaskSubmitReq{Model: happyWanOrbiModel, Duration: 9}, wantRej: true},
		{name: "orbi 高于 45 秒 400", req: relaycommon.TaskSubmitReq{Model: happyWanOrbiModel, Duration: 46}, wantRej: true},
		{name: "z-prime 未传默认 10 秒", req: relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel}, want: 10},
		{name: "z-prime 显式 10 秒合法（下界）", req: relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel, Duration: 10}, want: 10},
		{name: "z-prime 显式 45 秒合法（上界）", req: relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel, Duration: 45}, want: 45},
		{name: "z-prime 低于 10 秒 400（实测上游受理后异步判失败）", req: relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel, Duration: 9}, wantRej: true},
		{name: "z-prime 5 秒 400（文档口径不可信，以实测为准）", req: relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel, Duration: 5}, wantRej: true},
		{name: "z-prime 高于 45 秒 400", req: relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel, Duration: 46}, wantRej: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			taskErr := validateExplicitDurationForModel(tc.req)
			if tc.wantRej {
				require.NotNil(t, taskErr, "越界时长必须 400，不能夹紧")
				assert.Equal(t, 400, taskErr.StatusCode)
				return
			}
			require.Nil(t, taskErr)
			assert.Equal(t, tc.want, resolveDurationForModel(tc.req, tc.req.Model))
		})
	}
}

func TestHappyWanNewModelsResolutionDefaults(t *testing.T) {
	cases := []struct {
		raw  string
		orbi string
		z    string
	}{
		{"", "480P", "720P"},
		{"480P", "480P", "480P"},
		{"720p", "720P", "720P"},
		{"1080P", "1080P", "1080P"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.orbi, resolveResolutionForModel(
			relaycommon.TaskSubmitReq{Model: happyWanOrbiModel, Resolution: tc.raw}, happyWanOrbiModel))
		assert.Equal(t, tc.z, resolveResolutionForModel(
			relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel, Resolution: tc.raw}, zHappyWanPrimeModel))
	}
	for _, model := range []string{happyWanOrbiModel, zHappyWanPrimeModel} {
		for _, raw := range []string{"4K", "2160P", "2K", "144P"} {
			taskErr := validateHappyWanExplicitResolution(
				relaycommon.TaskSubmitReq{Model: model, Resolution: raw})
			require.NotNil(t, taskErr, "%s 显式 %s 必须 400", model, raw)
			assert.Equal(t, 400, taskErr.StatusCode)
		}
	}
}

func TestHappyWanNewModelsRatioWhitelist(t *testing.T) {
	// orbi：7 档画幅（含 adaptive），缺省 16:9。
	orbiCases := []struct{ raw, want string }{
		{"", "16:9"},
		{"16:9", "16:9"},
		{"9:16", "9:16"},
		{"21:9", "21:9"},
		{"adaptive", "adaptive"},
		{"auto", "16:9"}, // 不在白名单 → 缺省 16:9
	}
	for _, tc := range orbiCases {
		assert.Equal(t, tc.want, resolveRatio(
			relaycommon.TaskSubmitReq{Model: happyWanOrbiModel, Ratio: tc.raw}), "orbi ratio=%q", tc.raw)
	}

	// z-prime：只支持 16:9 / 9:16，缺省 16:9；其它写法（含 adaptive/21:9）回退 16:9。
	zCases := []struct{ raw, want string }{
		{"", "16:9"},
		{"16:9", "16:9"},
		{"9:16", "9:16"},
		{"adaptive", "16:9"},
		{"4:3", "16:9"},
		{"21:9", "16:9"},
	}
	for _, tc := range zCases {
		assert.Equal(t, tc.want, resolveRatio(
			relaycommon.TaskSubmitReq{Model: zHappyWanPrimeModel, Ratio: tc.raw}), "z-prime ratio=%q", tc.raw)
	}
}

func TestHappyWanNewModelsMediaContract(t *testing.T) {
	image := relaycommon.TaskMedia{Type: "reference_image", URL: "https://example.com/a.jpg"}
	video := relaycommon.TaskMedia{Type: "reference_video", URL: "https://example.com/a.mp4"}
	audio := relaycommon.TaskMedia{Type: "reference_audio", URL: "https://example.com/a.mp3"}
	first := relaycommon.TaskMedia{Type: "first_frame", URL: "https://example.com/f.jpg"}
	last := relaycommon.TaskMedia{Type: "last_frame", URL: "https://example.com/l.jpg"}

	// orbi：首帧/尾帧合法，尾帧需首帧，且可与参考素材同时提交。
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{first}, happyWanOrbiModel))
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{first, last}, happyWanOrbiModel))
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{first, last, image, video, audio}, happyWanOrbiModel))
	require.Error(t, validateMedia([]relaycommon.TaskMedia{last}, happyWanOrbiModel), "尾帧依赖首帧")
	require.Error(t, validateMedia([]relaycommon.TaskMedia{first, first}, happyWanOrbiModel), "首帧只能一张")
	// orbi 文档未要求参考音频必须配图/视频（「三类素材可以混合使用」）。
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{audio}, happyWanOrbiModel))
	// orbi 参考视频最多 1 段。
	require.Error(t, validateMedia([]relaycommon.TaskMedia{video, video}, happyWanOrbiModel))

	// z-prime：不支持首尾帧，其余按 50/10/10/70。
	err := validateMedia([]relaycommon.TaskMedia{first}, zHappyWanPrimeModel)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不支持首尾帧")
	videos := make([]relaycommon.TaskMedia, 0, happyWanMaxReferenceVideos+1)
	for i := 0; i <= happyWanMaxReferenceVideos; i++ {
		videos = append(videos, video)
	}
	require.NoError(t, validateMedia(videos[:happyWanMaxReferenceVideos], zHappyWanPrimeModel))
	require.Error(t, validateMedia(videos, zHappyWanPrimeModel), "超过 10 段视频必须本地 400")
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{audio}, zHappyWanPrimeModel))

	// 旧两档不被新模型放开影响：仍拒绝首尾帧、仍要求音频配图/视频。
	require.Error(t, validateMedia([]relaycommon.TaskMedia{first}, happyWanModel),
		"旧 happywan 仍不支持首尾帧")
}

func TestHappyWanNewModelsBillingDoesNotChargeReferenceVideo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{}

	billing := func(model, resolution string, duration int, refSeconds int) map[string]float64 {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("task_request", relaycommon.TaskSubmitReq{Model: model, Resolution: resolution, Duration: duration})
		if refSeconds > 0 {
			c.Set(refVideoSecondsContextKey, refSeconds)
		}
		return adaptor.EstimateBilling(c, &relaycommon.RelayInfo{OriginModelName: model})
	}

	// orbi：10 秒生成 + 30 秒参考视频 → 仍只按 10 秒计费（上游 billing_expr 只乘 output_seconds）。
	got := billing(happyWanOrbiModel, "720P", 10, 30)
	require.NotNil(t, got)
	assert.InDelta(t, float64(10), got["seconds"], 1e-9)
	assert.InDelta(t, 0.31/0.18, got["size"], 1e-9)

	got = billing(happyWanOrbiModel, "1080P", 45, 0)
	assert.InDelta(t, float64(45), got["seconds"], 1e-9)
	assert.InDelta(t, 0.57/0.18, got["size"], 1e-9)

	// z-prime：10 秒生成 + 20 秒参考 → 只按 10 秒。
	got = billing(zHappyWanPrimeModel, "720P", 10, 20)
	require.NotNil(t, got)
	assert.InDelta(t, float64(10), got["seconds"], 1e-9)
	assert.InDelta(t, 0.466/0.258, got["size"], 1e-9)

	got = billing(zHappyWanPrimeModel, "1080P", 30, 0)
	assert.InDelta(t, 0.869/0.258, got["size"], 1e-9)
}

func TestHappyWanOrbiRequestBodyFrames(t *testing.T) {
	// orbi：首尾帧拆到顶层 image_url / last_image_url；参考素材留 media；默认 480p / 16:9 / 10 秒。
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:  happyWanOrbiModel,
		Prompt: "窗边的纸页在风里翻动",
		Media: []relaycommon.TaskMedia{
			{Type: "first_frame", URL: "https://example.com/f.jpg"},
			{Type: "last_frame", URL: "https://example.com/l.jpg"},
			{Type: "reference_image", URL: "https://example.com/a.jpg"},
		},
	})
	require.NoError(t, err)
	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, happyWanOrbiModel, parsed["model"])
	assert.Equal(t, float64(10), parsed["seconds"])
	assert.Equal(t, "480p", parsed["resolution"])
	assert.Equal(t, "16:9", parsed["ratio"])
	assert.Equal(t, "https://example.com/f.jpg", parsed["image_url"])
	assert.Equal(t, "https://example.com/l.jpg", parsed["last_image_url"])
	media, ok := parsed["media"].([]interface{})
	require.True(t, ok)
	require.Len(t, media, 1, "首尾帧不留在 media 数组")
	assert.Equal(t, "reference_image", media[0].(map[string]interface{})["type"])

	// orbi 只传首帧也可以。
	body, err = (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:  happyWanOrbiModel,
		Prompt: "首帧",
		Media:  []relaycommon.TaskMedia{{Type: "first_frame", URL: "https://example.com/f.jpg"}},
	})
	require.NoError(t, err)
	var firstOnly map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &firstOnly))
	assert.Equal(t, "https://example.com/f.jpg", firstOnly["image_url"])
	assert.NotContains(t, firstOnly, "last_image_url")
	assert.NotContains(t, firstOnly, "media")

	// z-prime：默认 720p / 16:9 / 10 秒，不认首尾帧。
	body, err = (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:  zHappyWanPrimeModel,
		Prompt: "文本生成",
	})
	require.NoError(t, err)
	var zParsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &zParsed))
	assert.Equal(t, zHappyWanPrimeModel, zParsed["model"])
	assert.Equal(t, float64(10), zParsed["seconds"])
	assert.Equal(t, "720p", zParsed["resolution"])
	assert.Equal(t, "16:9", zParsed["ratio"])
	assert.NotContains(t, zParsed, "media")

	_, err = (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:  zHappyWanPrimeModel,
		Prompt: "首尾帧",
		Media:  []relaycommon.TaskMedia{{Type: "first_frame", URL: "https://example.com/f.jpg"}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不支持首尾帧")
}

// 显式传像素尺寸时按短边推档（orbi / z-prime）；不卖的尺寸（4K）必须 400。
func TestHappyWanNewModelsPixelSize(t *testing.T) {
	cases := []struct {
		model, size, want string
	}{
		{happyWanOrbiModel, "1920x1080", "1080P"},
		{happyWanOrbiModel, "1280x720", "720P"},
		{happyWanOrbiModel, "854×480", "480P"},
		{zHappyWanPrimeModel, "1920x1080", "1080P"},
		{zHappyWanPrimeModel, "720x1280", "720P"},
		{zHappyWanPrimeModel, "854x480", "480P"},
	}
	for _, tc := range cases {
		req := relaycommon.TaskSubmitReq{Model: tc.model, Size: tc.size}
		assert.Equal(t, tc.want, resolveResolutionForModel(req, tc.model), "%s size=%s", tc.model, tc.size)
	}

	for _, model := range []string{happyWanOrbiModel, zHappyWanPrimeModel} {
		taskErr := validateHappyWanExplicitResolution(
			relaycommon.TaskSubmitReq{Model: model, Size: "3840x2160"})
		require.NotNil(t, taskErr, "%s 显式 4K 尺寸必须 400", model)
		assert.Equal(t, 400, taskErr.StatusCode)

		// 比例写法塞进 size 不是像素尺寸，不应被尺寸闸门误拒。
		require.Nil(t, validateHappyWanExplicitResolution(
			relaycommon.TaskSubmitReq{Model: model, Size: "16:9"}))
	}
}

// 参考音频：orbi 文档「每段不超过 10 秒」（总计最多 100 秒）——
// 旧 happywan 的 30 秒合计口径会把上游接受的 4~10 段音频本地 400。
func TestHappyWanOrbiReferenceAudioLimits(t *testing.T) {
	gin.SetMode(gin.TestMode)

	ctxFor := func(model string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("task_request", relaycommon.TaskSubmitReq{Model: model})
		return c
	}

	// 4 段 × 9 秒 = 36 秒：orbi 应放行（旧口径 30 秒会拒）。
	media36 := []relaycommon.TaskMedia{
		{Type: "reference_audio", URL: dataURLAudio(9)},
		{Type: "reference_audio", URL: dataURLAudio(9)},
		{Type: "reference_audio", URL: dataURLAudio(9)},
		{Type: "reference_audio", URL: dataURLAudio(9)},
	}
	require.NoError(t, (&TaskAdaptor{}).setReferenceAudioSeconds(ctxFor(happyWanOrbiModel), media36),
		"orbi 4×9=36 秒在文档允许范围内")

	// 单段 11 秒：orbi 必须拒（每段 ≤10 秒）。
	media11 := []relaycommon.TaskMedia{{Type: "reference_audio", URL: dataURLAudio(11)}}
	err := (&TaskAdaptor{}).setReferenceAudioSeconds(ctxFor(happyWanOrbiModel), media11)
	require.Error(t, err)
	require.True(t, isReferenceLimitError(err))
	require.Contains(t, err.Error(), "单段参考音频")

	// 旧两档 / z-prime 维持原 30 秒合计口径（不被新模型放开）。
	for _, model := range []string{happyWanModel, zHappyWanPrimeModel} {
		err := (&TaskAdaptor{}).setReferenceAudioSeconds(ctxFor(model), media36)
		require.Error(t, err, "%s 维持 30 秒合计上限", model)
		require.Contains(t, err.Error(), "总时长")
	}
}

// o-happywan（2026-12-28 接入，2026-12-30 上游涨价至 3/4/5）：按条 + 分辨率档，
// 上游 3/4/5 → 对外 4/5/6 元/条。
// 绝不返回 seconds（否则 ¥4 × 45 秒 = ¥180），缺省分辨率显式 480P，
// 时长 2–45 整秒，参考视频秒数不并入计费也不做 fail-loud 探测。
func TestOHappyWanPerCallBilling(t *testing.T) {
	adaptor := &TaskAdaptor{}
	billing := func(resolution string, duration int) map[string]float64 {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("task_request", relaycommon.TaskSubmitReq{
			Model: oHappyWanModel, Resolution: resolution, Duration: duration,
		})
		return adaptor.EstimateBilling(c, &relaycommon.RelayInfo{OriginModelName: oHappyWanModel})
	}
	for _, tc := range []struct {
		resolution string
		wantSize   float64
	}{
		{"", 1.0},
		{"480P", 1.0},
		{"720P", 5.0 / 4.0},
		{"1080P", 6.0 / 4.0},
	} {
		got := billing(tc.resolution, 45)
		require.NotNil(t, got)
		assert.InDelta(t, tc.wantSize, got["size"], 1e-9, "resolution=%q", tc.resolution)
		assert.NotContains(t, got, "seconds", "按条模型绝不能带 seconds 倍率")
	}
	prices := ratio_setting.GetDefaultModelPriceMap()
	price, ok := prices[oHappyWanModel]
	require.True(t, ok)
	assert.InDelta(t, 4.0/7.3, price, 1e-12)
	assert.Equal(t, oHappyWanDefaultResolution, defaultResolutionForModel(oHappyWanModel))
	assert.Equal(t, oHappyWanMinDuration, happyWanModelMinDuration(oHappyWanModel))
	assert.Equal(t, oHappyWanDefaultDuration, happyWanModelDefaultDuration(oHappyWanModel))
	assert.True(t, isHappyWanModel(oHappyWanModel), "复用 happywan 请求体与素材契约")
}

func TestOHappyWanRequestBodyDefaults(t *testing.T) {
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:  oHappyWanModel,
		Prompt: "一只猫",
	})
	require.NoError(t, err)
	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, oHappyWanModel, parsed["model"])
	assert.Equal(t, "480p", parsed["resolution"], "缺省显式下发最低价档 480P")
	assert.Equal(t, float64(oHappyWanDefaultDuration), parsed["seconds"])
}
