package miliapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMain 让 ModelPrice / 档位倍率在测试里是「上线时的那一份配置」，
// 否则默认价读出来是 0，价格断言就变成假通过。
func TestMain(m *testing.M) {
	ratio_setting.InitRatioSettings()
	os.Exit(m.Run())
}

// newTestContext 构造一次真实提交所需的 gin.Context / RelayInfo。
// ValidateMultipartDirect 会解析 body 并 StoreTaskRequest（写 info.Action），
// 所以 TaskRelayInfo 必须显式初始化，body 也必须真的存在。
func newTestContext(t *testing.T, body string) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	info := &relaycommon.RelayInfo{
		OriginModelName: MiliSeedance25,
		ChannelMeta:     &relaycommon.ChannelMeta{},
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{},
	}
	return c, info
}

func newAdaptor() *TaskAdaptor {
	return &TaskAdaptor{baseURL: "https://api.miliapi.com", apiKey: "sk-test"}
}

func newRelayInfo(modelName string) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		OriginModelName: modelName,
		ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: modelName},
	}
}

// ────────────────────────────────────────────────────────────────────────────
// 模型登记与计价口径
// ────────────────────────────────────────────────────────────────────────────

func TestModelListAndChannelName(t *testing.T) {
	require.Equal(t, []string{"ak-seedance2.5"}, (&TaskAdaptor{}).GetModelList())
	require.Equal(t, "米粒 API", (&TaskAdaptor{}).GetChannelName())
}

// 按次一口价：EstimateBilling 必须返回 nil。
// 带上 seconds 倍率会变成「¥5 × 30 秒 = ¥150」这种错价（上游按条收 ¥3）。
func TestEstimateBillingIsFlatPerVideo(t *testing.T) {
	adaptor := &TaskAdaptor{}
	require.Nil(t, adaptor.EstimateBilling(nil, nil))
	require.Nil(t, adaptor.EstimateBilling(nil, newRelayInfo(MiliSeedance25)))
}

// 未登记能力表的模型一律本地拒单：拿不到参数边界就无法保证「本地放行的上游也认」。
func TestValidateRejectsUnknownModel(t *testing.T) {
	c, info := newTestContext(t, `{"model":"ak-seedance2.5","prompt":"p"}`)
	info.OriginModelName = "seedance-2.5"
	taskErr := newAdaptor().ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Contains(t, taskErr.Message, "not supported")
}

func TestValidateRequiresPrompt(t *testing.T) {
	c, info := newTestContext(t, `{"model":"ak-seedance2.5","prompt":"   "}`)
	taskErr := newAdaptor().ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Contains(t, taskErr.Message, "prompt")
}

// ────────────────────────────────────────────────────────────────────────────
// 分辨率 / 时长
// ────────────────────────────────────────────────────────────────────────────

func TestResolveResolutionOnly720p(t *testing.T) {
	caps, ok := capabilityFor(MiliSeedance25)
	require.True(t, ok)

	for _, provided := range []string{"", "720p", "720P", "720"} {
		resolution, err := resolveResolution(relaycommon.TaskSubmitReq{Resolution: provided}, caps)
		require.NoError(t, err, provided)
		assert.Equal(t, "720p", resolution)
	}

	for _, provided := range []string{"480p", "1080p", "1080P", "4k"} {
		_, err := resolveResolution(relaycommon.TaskSubmitReq{Resolution: provided}, caps)
		require.Error(t, err, "%s 不支持，必须报错而不是静默改档", provided)
		assert.Contains(t, err.Error(), "only supports 720p")
	}
}

// 上游口径：纯文字或 ≤9 张图 4–30 秒；>9 张图或含任意音视频 5–30 秒。
func TestResolveSecondsRanges(t *testing.T) {
	caps, _ := capabilityFor(MiliSeedance25)

	// 未传 → 与上游默认一致（30 秒），且总是显式下发。
	seconds, err := resolveSeconds(relaycommon.TaskSubmitReq{}, caps, 0, false)
	require.NoError(t, err)
	assert.Equal(t, defaultSeconds, seconds)

	for _, value := range []int{4, 10, 30} {
		seconds, err := resolveSeconds(relaycommon.TaskSubmitReq{Duration: value}, caps, 0, false)
		require.NoError(t, err, "%d 秒应在纯文字 4–30 区间", value)
		assert.Equal(t, value, seconds)
	}
	for _, value := range []int{1, 3, 31} {
		_, err := resolveSeconds(relaycommon.TaskSubmitReq{Duration: value}, caps, 0, false)
		require.Error(t, err, "%d 秒越界，必须 400", value)
	}

	// 超过 9 张图：下限抬到 5 秒。
	_, err = resolveSeconds(relaycommon.TaskSubmitReq{Duration: 4}, caps, 10, false)
	require.Error(t, err, "10 张图时 4 秒低于 5 秒下限")
	assert.Contains(t, err.Error(), "5-30")

	// 含音视频：同样抬到 5 秒。
	_, err = resolveSeconds(relaycommon.TaskSubmitReq{Duration: 4}, caps, 1, true)
	require.Error(t, err, "含音视频时 4 秒低于 5 秒下限")
	assert.Contains(t, err.Error(), "5-30")

	seconds, err = resolveSeconds(relaycommon.TaskSubmitReq{Duration: 5}, caps, 10, true)
	require.NoError(t, err)
	assert.Equal(t, 5, seconds)

	// 顶层 seconds 与 duration 同权解析。
	seconds, err = resolveSeconds(relaycommon.TaskSubmitReq{Seconds: "8"}, caps, 0, false)
	require.NoError(t, err)
	assert.Equal(t, 8, seconds)
	_, err = resolveSeconds(relaycommon.TaskSubmitReq{Seconds: "abc"}, caps, 0, false)
	require.Error(t, err)

	// metadata 兜底。
	seconds, err = resolveSeconds(
		relaycommon.TaskSubmitReq{Metadata: map[string]any{"seconds": float64(12)}}, caps, 0, false)
	require.NoError(t, err)
	assert.Equal(t, 12, seconds)
}

// ────────────────────────────────────────────────────────────────────────────
// 画幅
// ────────────────────────────────────────────────────────────────────────────

// 21:9 是本渠道独有的档位（上游写明支持），size 写法必须能归一出来。
func TestRatioFromSizeCovers21x9(t *testing.T) {
	cases := map[string]string{
		"2560x1080": "21:9",
		"3440x1440": "21:9",
		"1920x1080": "16:9",
		"1080x1920": "9:16",
		"1440x1080": "4:3",
		"1080x1440": "3:4",
		"1024x1024": "1:1",
	}
	for size, want := range cases {
		got, ok := ratioFromSize(size)
		require.True(t, ok, size)
		assert.Equal(t, want, got, size)
	}
	if got, ok := ratioFromSize("1000x300"); ok {
		assert.NotEqual(t, "", got)
	}
}

func TestNormalizeRatio(t *testing.T) {
	assert.Equal(t, "16:9", normalizeRatio(" 16/9 "))
	assert.Equal(t, "16:9", normalizeRatio("16：9"))
	assert.Equal(t, "auto", normalizeRatio("AUTO"))
}

// 客户端传了不支持的档位必须本地 400（上游会直接拒单，白白建单再退款）。
func TestValidateRejectsUnsupportedRatio(t *testing.T) {
	c, info := newTestContext(t, `{"model":"ak-seedance2.5","prompt":"p","ratio":"2:1"}`)
	taskErr := newAdaptor().ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Contains(t, taskErr.Message, "ratio")
}

// 不传比例是合法的（上游省略 = auto），不能被本地补成 16:9。
func TestValidateLeavesRatioEmptyWhenOmitted(t *testing.T) {
	c, info := newTestContext(t, `{"model":"ak-seedance2.5","prompt":"p"}`)
	require.Nil(t, newAdaptor().ValidateRequestAndSetAction(c, info))
	plan, ok := c.Get(CtxKeyMiliPlan)
	require.True(t, ok)
	assert.Equal(t, "", plan.(miliPlan).body.Ratio)
}

// ────────────────────────────────────────────────────────────────────────────
// 素材翻译
// ────────────────────────────────────────────────────────────────────────────

// URL 有后缀 → 不填 name（上游自己从路径取）；无后缀 → 本地拒单并说清要补什么。
func TestBuildSingleFileRequiresSuffix(t *testing.T) {
	file, err := buildSingleFile("https://example.com/photo.png?sign=abc", "image")
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/photo.png?sign=abc", file.URL)
	assert.Equal(t, "", file.Name, "URL 已带后缀，不该重复填 name")

	_, err = buildSingleFile("https://example.com/assets/abc123", "image")
	require.Error(t, err, "无后缀又没 name 时上游无法识别类型，本地先拒")
	assert.Contains(t, err.Error(), ".png")

	_, err = buildSingleFile("https://example.com/photo.png", "audio")
	require.Error(t, err, "后缀必须与素材类型匹配")
}

// data URI 从 MIME 推后缀填 name：Base64 素材上游强制要求 name。
func TestBuildSingleFileDataURIName(t *testing.T) {
	file, err := buildSingleFile("data:image/png;base64,AAAA", "image")
	require.NoError(t, err)
	assert.Equal(t, "reference.png", file.Name)
	assert.Equal(t, "data:image/png;base64,AAAA", file.Data)
	assert.Equal(t, "", file.URL)

	_, err = buildSingleFile("data:application/octet-stream;base64,AAAA", "image")
	require.Error(t, err, "MIME 推不出后缀时不能猜")
}

func TestBuildFilesLimits(t *testing.T) {
	caps, _ := capabilityFor(MiliSeedance25)
	adaptor := newAdaptor()

	images := make([]string, 0, 31)
	for i := 0; i < 31; i++ {
		images = append(images, "https://example.com/img.png")
	}
	_, _, err := adaptor.buildFiles(relaycommon.TaskSubmitReq{Images: images}, caps)
	require.Error(t, err, "31 张超过 30 张上限")
	assert.Contains(t, err.Error(), "at most 30 reference images")

	images = images[:30]
	files, counts, err := adaptor.buildFiles(relaycommon.TaskSubmitReq{Images: images}, caps)
	require.NoError(t, err)
	require.Len(t, files, 30)
	assert.Equal(t, 30, counts["image"])

	audios := make([]string, 0, 11)
	for i := 0; i < 11; i++ {
		audios = append(audios, "https://example.com/a.mp3")
	}
	_, _, err = adaptor.buildFiles(relaycommon.TaskSubmitReq{Audios: audios}, caps)
	require.Error(t, err, "11 段音频超过 10 段上限")
}

// 首尾帧在本渠道没有独立参数（上游文档写明），按参考图提交；
// media.type 归一后必须进 files[] 的图片位。
func TestKindOfMediaTypeMapsFramesToImages(t *testing.T) {
	for _, kind := range []string{"first_frame", "last_frame", "reference_image", "image"} {
		normalized, ok := kindOfMediaType(kind)
		require.True(t, ok, kind)
		assert.Equal(t, "image", normalized, kind)
	}
	_, ok := kindOfMediaType("mask")
	assert.False(t, ok)
}

// ────────────────────────────────────────────────────────────────────────────
// 请求构造与幂等键
// ────────────────────────────────────────────────────────────────────────────

func TestBuildRequestBodyUsesPlanAndUpstreamModel(t *testing.T) {
	c, _ := newTestContext(t, `{}`)
	c.Set(CtxKeyMiliIdempotencyKey, "idem-1")
	c.Set(CtxKeyMiliPlan, miliPlan{
		body: miliSubmitBody{
			Model:      MiliSeedance25,
			Prompt:     "湖边木船",
			Seconds:    4,
			Resolution: "720p",
			Ratio:      "21:9",
		},
		idempotencyKey: "idem-1",
	})

	info := newRelayInfo(MiliSeedance25)
	info.UpstreamModelName = "ak-seedance2.5-upstream"
	reader, err := newAdaptor().BuildRequestBody(c, info)
	require.NoError(t, err)
	raw, err := io.ReadAll(reader)
	require.NoError(t, err)

	var body map[string]any
	require.NoError(t, common.Unmarshal(raw, &body))
	assert.Equal(t, "ak-seedance2.5-upstream", body["model"], "渠道 model_mapping 必须生效")
	assert.Equal(t, "湖边木船", body["prompt"])
	assert.Equal(t, float64(4), body["seconds"])
	assert.Equal(t, "720p", body["resolution"])
	assert.Equal(t, "21:9", body["ratio"])
	_, hasFiles := body["files"]
	assert.False(t, hasFiles, "没有素材时不该下发空的 files")

	// 幂等键必须进请求头：同键同参重放，上游不重复建单、不重复计费。
	req, err := http.NewRequest(http.MethodPost, "https://api.miliapi.com/v1/videos", nil)
	require.NoError(t, err)
	require.NoError(t, newAdaptor().BuildRequestHeader(c, req, info))
	assert.Equal(t, "idem-1", req.Header.Get("Idempotency-Key"))
	assert.Equal(t, "Bearer sk-test", req.Header.Get("Authorization"))
}

// 幂等键要按「同一次客户端请求」缓存：重试换渠道会重跑校验，
// 若每次新 UUID，上游幂等永远不命中，超时重投就重复扣费。
func TestValidateCachesIdempotencyKey(t *testing.T) {
	c, info := newTestContext(t, `{"model":"ak-seedance2.5","prompt":"p"}`)
	adaptor := newAdaptor()
	require.Nil(t, adaptor.ValidateRequestAndSetAction(c, info))
	first := c.GetString(CtxKeyMiliIdempotencyKey)
	require.NotEmpty(t, first)

	require.Nil(t, adaptor.ValidateRequestAndSetAction(c, info))
	assert.Equal(t, first, c.GetString(CtxKeyMiliIdempotencyKey))
}

// base_url 写成 ".../v1" 或纯域名都要拼出同一个提交地址。
func TestNormalizeBaseURL(t *testing.T) {
	assert.Equal(t, "https://api.miliapi.com", normalizeBaseURL("https://api.miliapi.com/v1"))
	assert.Equal(t, "https://api.miliapi.com", normalizeBaseURL("https://api.miliapi.com/"))
	assert.Equal(t, "https://api.miliapi.com", normalizeBaseURL(" https://api.miliapi.com "))

	adaptor := &TaskAdaptor{baseURL: normalizeBaseURL("https://api.miliapi.com/v1")}
	submitURL, err := adaptor.BuildRequestURL(newRelayInfo(MiliSeedance25))
	require.NoError(t, err)
	assert.Equal(t, "https://api.miliapi.com/v1/videos", submitURL)
}

// ────────────────────────────────────────────────────────────────────────────
// 轮询结果解析
// ────────────────────────────────────────────────────────────────────────────

func TestParseTaskResultStatusMapping(t *testing.T) {
	cases := []struct {
		body     string
		status   model.TaskStatus
		progress string
	}{
		{`{"status":"queued","progress":0}`, model.TaskStatusQueued, ""},
		{`{"status":"in_progress","progress":42}`, model.TaskStatusInProgress, "42%"},
		{`{"status":"completed","progress":100}`, model.TaskStatusSuccess, ""},
		{`{"status":"failed","error":{"code":"video_generation_failed","message":"当前生成资源暂时不足"}}`, model.TaskStatusFailure, ""},
	}
	for _, tc := range cases {
		result, err := newAdaptor().ParseTaskResult([]byte(tc.body))
		require.NoError(t, err, tc.body)
		assert.Equal(t, string(tc.status), result.Status, tc.body)
		assert.Equal(t, tc.progress, result.Progress, tc.body)
		// 成片地址一律不透传：客户从本站 /content 代理取片。
		assert.Equal(t, "", result.Url, tc.body)
	}
}

// 资源不足不是内容违规：失败原因必须说「稍后重试」，不能让客户以为提示词有问题。
func TestParseTaskResultCapacityFailureReason(t *testing.T) {
	result, err := newAdaptor().ParseTaskResult([]byte(
		`{"status":"failed","error":{"code":"generation_capacity_unavailable","message":"资源不足"}}`))
	require.NoError(t, err)
	require.Equal(t, string(model.TaskStatusFailure), result.Status)
	assert.Contains(t, result.Reason, "资源暂时不足")
}

// 未知状态保持 queued，不判失败（状态字段抖动不该让客户白付一单）。
func TestParseTaskResultUnknownStatusStaysQueued(t *testing.T) {
	result, err := newAdaptor().ParseTaskResult([]byte(`{"status":"saving"}`))
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusQueued), result.Status)
}

// metadata.media 兼容：解码层不会把 metadata.media 展开成 req.Media，
// 适配器不读就是静默丢素材（客户付钱拿到一条没参考的片）。
func TestBuildFilesReadsMetadataMedia(t *testing.T) {
	caps, _ := capabilityFor(MiliSeedance25)
	adaptor := newAdaptor()

	req := relaycommon.TaskSubmitReq{
		Metadata: map[string]any{
			"media": []any{
				map[string]any{"type": "reference_image", "url": "https://example.com/a.png"},
				map[string]any{"type": "first_frame", "url": "https://example.com/b.jpg"},
			},
		},
	}
	files, counts, err := adaptor.buildFiles(req, caps)
	require.NoError(t, err)
	require.Len(t, files, 2, "metadata.media 里的素材必须进 files[]")
	assert.Equal(t, 2, counts["image"])
	assert.Equal(t, "https://example.com/b.jpg", files[1].URL, "顺序按客户端给的顺序")

	// 顶层 media[] 非空时不再看 metadata，避免同一份素材被算两遍。
	req.Media = []relaycommon.TaskMedia{{Type: "reference_image", URL: "https://example.com/c.png"}}
	files, counts, err = adaptor.buildFiles(req, caps)
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, 1, counts["image"])
}

// 上游文档只点名 PNG/JPEG 图片、MP4 视频、MP3/WAV 音频。
// 常见但未列的 .webp / .mov 本地拒：未知规格明确失败，
// 不赌「上游可能会认」——赌错就是建单扣费后再失败退款。
func TestBuildSingleFileRejectsUndocumentedFormats(t *testing.T) {
	for _, tc := range []struct{ url, kind string }{
		{"https://example.com/a.webp", "image"},
		{"https://example.com/a.mov", "video"},
		{"https://example.com/a.m4a", "audio"},
	} {
		_, err := buildSingleFile(tc.url, tc.kind)
		require.Error(t, err, "%s 不在上游文档格式表内，必须本地拒", tc.url)
	}

	_, err := buildSingleFile("data:image/webp;base64,AAAA", "image")
	require.Error(t, err)
	_, err = buildSingleFile("data:video/quicktime;base64,AAAA", "video")
	require.Error(t, err)
}
