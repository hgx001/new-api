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

// happywan / happywan-prime（2026-12-08 接入）的上游口径
//（/api/pricing + /v1/models + docs 动态专节，2026-12-08 实查）：
//
//	「HappyWan 视频生成，支持 480P、720P、1080P，2–45 秒。支持文生、首尾帧与
//	 多模态参考，最多 50 张图、10 条视频、10 段音频。」
//	计费：(seconds + input_video_seconds) × 0.13/0.26/0.52（prime 0.208/0.416/0.819）
//
// 对外（用户 2026-12-08「跟上游对齐，每一档 +¥0.05」）：
//
//	happywan        0.18 / 0.31 / 0.57 元/秒
//	happywan-prime  0.258 / 0.466 / 0.869 元/秒
//
// ⚠️ 这两个模型当天先叫 happy-horse-2.0 / -prime 且按条计费，之后上游改名并
// 改为按秒 —— 这组测试钉死的是**改名后的口径**。首尾帧上游支持，但**本站不开放**
// （用户「不支持首尾帧就行，有全能参考就行」），本地 400。

func TestHappyWanRegisteredInModelList(t *testing.T) {
	registered := make(map[string]bool, len(ModelList))
	for _, m := range ModelList {
		registered[m] = true
	}
	for _, model := range []string{happyWanModel, happyWanPrimeModel} {
		assert.True(t, registered[model], "%s 必须在 ModelList 里（否则「同步上游模型」会把它删掉）", model)
		upstream, err := upstreamModelFor(model)
		require.NoError(t, err)
		assert.Equal(t, model, upstream, "公开名 == 上游 ID")
	}

	// 旧名必须彻底消失：上游 /v1/models 里已经没有 happy-horse-*。
	for _, legacy := range []string{"happy-horse-2.0", "happy-horse-2.0-prime"} {
		_, err := upstreamModelFor(legacy)
		assert.Error(t, err, "旧名 %s 不能再被接受", legacy)
	}

	// ⚠️ 按秒计费：登记进 TaskPerCallModels 会清空 size/seconds 倍率，
	// 变成一条固定价（与 wan-3.0-pro 的坑相反：那个是绝不能进，这个是绝不能进）。
	for _, model := range []string{happyWanModel, happyWanPrimeModel} {
		assert.False(t, constant.IsTaskPerCallModel(model),
			"%s 是按秒 + 分辨率分档，不能进 TaskPerCallModels", model)
	}
}

func TestHappyWanDurationBounds(t *testing.T) {
	cases := []struct {
		name    string
		req     relaycommon.TaskSubmitReq
		want    int
		wantRej bool
	}{
		{name: "未传默认 15 秒", req: relaycommon.TaskSubmitReq{Model: happyWanModel}, want: 15},
		{name: "显式 2 秒合法（下界）", req: relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 2}, want: 2},
		{name: "显式 45 秒合法（上界）", req: relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 45}, want: 45},
		{name: "prime 同样到 45 秒", req: relaycommon.TaskSubmitReq{Model: happyWanPrimeModel, Duration: 45}, want: 45},
		{name: "低于 2 秒 400", req: relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 1}, wantRej: true},
		{name: "高于 45 秒 400", req: relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 46}, wantRej: true},
		{name: "seconds 字符串写法 20 秒", req: relaycommon.TaskSubmitReq{Model: happyWanPrimeModel, Seconds: "20"}, want: 20},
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

// 三档都在售且逐档定价：480P 是最便宜的一档，不能被静默升到 720P。
func TestHappyWanResolutions(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"480P", "480P"},
		{"480", "480P"},
		{"720P", "720P"},
		{"1080p", "1080P"},
		{"", "720P"},
	}
	for _, tc := range cases {
		req := relaycommon.TaskSubmitReq{Model: happyWanModel, Resolution: tc.raw}
		assert.Equal(t, tc.want, resolveResolutionForModel(req, req.Model), "resolution=%q", tc.raw)
		req.Model = happyWanPrimeModel
		assert.Equal(t, tc.want, resolveResolutionForModel(req, req.Model), "prime resolution=%q", tc.raw)
	}

	// 不在售 / 不认识的档位必须 fail-loud：否则会静默落 720P（「要 4K 拿到 720P」）。
	for _, raw := range []string{"4K", "2160P", "2K", "144P", "高清"} {
		taskErr := validateHappyWanExplicitResolution(relaycommon.TaskSubmitReq{Model: happyWanModel, Resolution: raw})
		require.NotNil(t, taskErr, "显式 %s 必须 400", raw)
		assert.Equal(t, 400, taskErr.StatusCode)
	}
	require.Nil(t, validateHappyWanExplicitResolution(relaycommon.TaskSubmitReq{Model: happyWanModel}),
		"没传分辨率不能用这条闸门拦")
}

func TestHappyWanRatioWhitelist(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"16:9", "16:9"},
		{"9:16", "9:16"},
		{"1:1", "1:1"},
		{"4:3", "4:3"},
		{"3:4", "3:4"},
		{"21:9", "21:9"},
		{"adaptive", "adaptive"}, // 上游专节支持的画幅（不是 auto）
		{"auto", "adaptive"},     // 不在白名单 → 落缺省、不 400
		{"", "adaptive"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want,
			resolveRatio(relaycommon.TaskSubmitReq{Model: happyWanModel, Ratio: tc.raw}), "ratio=%q", tc.raw)
	}
}

// 计费：按秒 × 分辨率档，且**参考视频秒数并入**。少了 seconds = 一条固定价；
// 少了参考视频秒数 = 少收参考时长（上游 billing_expr 就是 seconds + input_video_seconds）。
func TestHappyWanBillingIsPerSecondByResolution(t *testing.T) {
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

	// 基准档 480P（¥0.18/秒）：720P 0.31/0.18、1080P 0.57/0.18。
	got := billing(happyWanModel, "480P", 15, 0)
	require.NotNil(t, got)
	assert.InDelta(t, float64(15), got["seconds"], 1e-9)
	assert.InDelta(t, 1.0, got["size"], 1e-9)

	got = billing(happyWanModel, "720P", 15, 0)
	assert.InDelta(t, float64(15), got["seconds"], 1e-9)
	assert.InDelta(t, 0.31/0.18, got["size"], 1e-9)

	got = billing(happyWanModel, "1080P", 45, 0)
	assert.InDelta(t, float64(45), got["seconds"], 1e-9)
	assert.InDelta(t, 0.57/0.18, got["size"], 1e-9)

	// 参考视频秒数并入 seconds（与 hk-wan3/kivo 相反）。
	got = billing(happyWanModel, "720P", 10, 30)
	assert.InDelta(t, float64(40), got["seconds"], 1e-9, "10 秒生成 + 30 秒参考 = 计费 40 秒")
	assert.InDelta(t, 0.31/0.18, got["size"], 1e-9)

	// prime 是另一件商品：0.466/0.258、0.869/0.258。
	got = billing(happyWanPrimeModel, "720P", 15, 0)
	assert.InDelta(t, 0.466/0.258, got["size"], 1e-9)
	got = billing(happyWanPrimeModel, "1080P", 15, 0)
	assert.InDelta(t, 0.869/0.258, got["size"], 1e-9)
}

// 基价落库口径：480P 基准（happywan ¥0.18/秒、prime ¥0.258/秒），内部按 USD 等值（÷7.3）存。
func TestHappyWanDefaultPrice(t *testing.T) {
	prices := ratio_setting.GetDefaultModelPriceMap()
	price, ok := prices[happyWanModel]
	require.True(t, ok)
	assert.InDelta(t, 0.18/7.3, price, 1e-12)

	price, ok = prices[happyWanPrimeModel]
	require.True(t, ok)
	assert.InDelta(t, 0.258/7.3, price, 1e-12)
}

func TestHappyWanMediaContract(t *testing.T) {
	image := relaycommon.TaskMedia{Type: "reference_image", URL: "https://example.com/a.jpg"}
	video := relaycommon.TaskMedia{Type: "reference_video", URL: "https://example.com/a.mp4"}
	audio := relaycommon.TaskMedia{Type: "reference_audio", URL: "https://example.com/a.mp3"}
	first := relaycommon.TaskMedia{Type: "first_frame", URL: "https://example.com/f.jpg"}
	last := relaycommon.TaskMedia{Type: "last_frame", URL: "https://example.com/l.jpg"}

	for _, model := range []string{happyWanModel, happyWanPrimeModel} {
		require.NoError(t, validateMedia([]relaycommon.TaskMedia{image, video, audio}, model),
			"%s 支持全能参考（图/视频/音频）", model)
		// 上游专节：参考音频需配合图片或视频。
		require.Error(t, validateMedia([]relaycommon.TaskMedia{audio}, model),
			"只有参考音频必须本地 400")
		// 首尾帧：本站不开放。
		err := validateMedia([]relaycommon.TaskMedia{first, last}, model)
		require.Error(t, err, "%s 不支持首尾帧，必须本地 400", model)
		assert.Contains(t, err.Error(), "不支持首尾帧")
	}
	require.Error(t, validateMedia([]relaycommon.TaskMedia{first, last}, magi2Model),
		"反向：magi-2 也不收首尾帧，别把闸门整段拆了")

	// 数量上限：50 图 / 10 视频 / 10 音频（合计 ≤70）。
	images := make([]relaycommon.TaskMedia, 0, happyWanMaxReferenceImages+1)
	for i := 0; i <= happyWanMaxReferenceImages; i++ {
		images = append(images, image)
	}
	require.Error(t, validateMedia(images, happyWanModel), "超过 50 张图必须本地 400")
	require.NoError(t, validateMedia(images[:happyWanMaxReferenceImages], happyWanModel),
		"正好 50 张图必须放行")

	videos := make([]relaycommon.TaskMedia, 0, happyWanMaxReferenceVideos+1)
	for i := 0; i <= happyWanMaxReferenceVideos; i++ {
		videos = append(videos, video)
	}
	require.Error(t, validateMedia(videos, happyWanModel), "超过 10 段视频必须本地 400")

	audios := make([]relaycommon.TaskMedia, 0, happyWanMaxReferenceAudios+1)
	for i := 0; i <= happyWanMaxReferenceAudios; i++ {
		audios = append(audios, image, audio)
	}
	require.Error(t, validateMedia(audios, happyWanModel), "超过 10 段音频必须本地 400")

	// 顶层数组（客户照 images/videos/audios 习惯传）必须被并入。
	media, err := buildMedia(relaycommon.TaskSubmitReq{
		Model:  happyWanModel,
		Prompt: "多模态参考",
		Images: []string{"https://example.com/a.jpg"},
		Videos: []string{"https://example.com/a.mp4"},
		Audios: []string{"https://example.com/a.mp3"},
	})
	require.NoError(t, err)
	counts := map[string]int{}
	for _, item := range media {
		counts[item.Type]++
	}
	assert.Equal(t, 1, counts["reference_image"])
	assert.Equal(t, 1, counts["reference_video"])
	assert.Equal(t, 1, counts["reference_audio"])
}

// 参考视频单条 / 合计上限 45 秒（上游 max_reference_seconds 默认值）：
// Wan 标准版的 15 秒会把 16–45 秒的参考片本地 400 掉，而这条线路是**收钱**的。
func TestHappyWanReferenceVideoLimit(t *testing.T) {
	seconds, err := probeReferenceVideoSecondsWithLimit(dataURLVideo(40), "", happyWanMaxReferenceVideoSeconds)
	require.NoError(t, err)
	assert.Equal(t, 40, seconds)

	_, err = probeReferenceVideoSecondsWithLimit(dataURLVideo(40), "", maxReferenceVideoSeconds)
	require.Error(t, err, "默认口径（15 秒）必须仍然拦 40 秒素材")
	assert.True(t, isReferenceLimitError(err))

	_, err = probeReferenceVideoSecondsWithLimit(dataURLVideo(46), "", happyWanMaxReferenceVideoSeconds)
	require.Error(t, err, "超过 45 秒仍要拦")
	assert.True(t, isReferenceLimitError(err))
}

// 有参考视频时，happywan 不受标准版「生成 ≤15 秒」约束（上游允许 2–45 且相加计费）。
func TestHappyWanGenerationWithReferenceVideoNotCappedAt15(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("task_request", relaycommon.TaskSubmitReq{Model: happyWanModel, Duration: 45})
	video := relaycommon.TaskMedia{Type: "reference_video", URL: "https://example.com/a.mp4"}
	require.Nil(t, validateGenerationSecondsWithReferenceVideo(c, []relaycommon.TaskMedia{video}, 45))

	// 反向：标准版仍然被 15 秒闸门拦（这条规则不能被 happywan 的例外放开）。
	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	c2.Set("task_request", relaycommon.TaskSubmitReq{Model: videoModel, Duration: 30})
	require.NotNil(t, validateGenerationSecondsWithReferenceVideo(c2, []relaycommon.TaskMedia{video}, 30))
}

// 请求体：seconds（整数）+ 小写 resolution + ratio + media；首尾帧不开放。
func TestHappyWanRequestBodyShape(t *testing.T) {
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:      happyWanModel,
		Prompt:     "窗边的纸页在风里翻动",
		Duration:   30,
		Resolution: "1080P",
		Ratio:      "adaptive",
		Media: []relaycommon.TaskMedia{
			{Type: "reference_image", URL: "https://example.com/a.jpg"},
			{Type: "reference_video", URL: "https://example.com/a.mp4"},
			{Type: "reference_audio", URL: "https://example.com/a.mp3"},
		},
	})
	require.NoError(t, err)

	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, happyWanModel, parsed["model"], "公开名 == 上游 ID")
	assert.Equal(t, float64(30), parsed["seconds"], "时长字段是 seconds（整数）")
	assert.NotContains(t, parsed, "duration", "不同时下发两个时长字段")
	assert.Equal(t, "1080p", parsed["resolution"], "分辨率下发小写")
	assert.Equal(t, "adaptive", parsed["ratio"])
	assert.NotContains(t, parsed, "size")
	assert.NotContains(t, parsed, "audio")
	assert.NotContains(t, parsed, "max_reference_seconds", "按上游默认 45 秒预扣即可")

	media, ok := parsed["media"].([]interface{})
	require.True(t, ok, "全能参考走 media 数组")
	require.Len(t, media, 3)
	for i, wantType := range []string{"reference_image", "reference_video", "reference_audio"} {
		item, ok := media[i].(map[string]interface{})
		require.True(t, ok)
		assert.Equal(t, wantType, item["type"])
	}
	assert.NotContains(t, parsed, "first_frame")
	assert.NotContains(t, parsed, "last_frame")

	// 带首尾帧的请求在 buildRequestBody（→ validateMedia）就被拒，不会发到上游。
	_, err = (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:  happyWanModel,
		Prompt: "首尾帧",
		Media:  []relaycommon.TaskMedia{{Type: "first_frame", URL: "https://example.com/f.jpg"}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不支持首尾帧")

	// prime 走同一个构造函数，只是 model 名不同；没素材时不发 media。
	body, err = (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:      happyWanPrimeModel,
		Prompt:     "同一段描述",
		Duration:   2,
		Resolution: "480P",
	})
	require.NoError(t, err)
	var primeBody map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &primeBody))
	assert.Equal(t, happyWanPrimeModel, primeBody["model"])
	assert.Equal(t, float64(2), primeBody["seconds"])
	assert.Equal(t, "480p", primeBody["resolution"])
	assert.Equal(t, "adaptive", primeBody["ratio"], "没传画幅 → 缺省 adaptive")
	assert.NotContains(t, primeBody, "media", "没有素材时不发 media")
}
