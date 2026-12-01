package youzanwan3

// seedance-2.5-kivo（2026-11-30 接入，有赞 Wan3，type=63）的契约与定价。
//
// 上游实况（api.youzan666.vip 的 /api/pricing，2026-11-30）：
//   - 卡片名「SD2.5特价渠道」，描述「SD2.5按秒稳定渠道」，tags「视频,系列:SD2.5」；
//   - **按秒 + 分辨率档**，参考视频 none/present 同价（不额外收费）；
//   - 成本 480p 0.20 / 720p 0.35 / 1080p 1.00 / 4k 1.80（元/秒）。
//
// 本站（用户 2026-11-30 口径）：
//   - 每档 +¥0.05/秒 → 480P ¥0.25 / 720P ¥0.40 / 1080P ¥1.05，**4K 不开卖**；
//   - 基准档取 **720P**（与缺省分辨率同档），480P 倍率 0.625、1080P 2.625；
//   - 时长 4–30 整数秒，不传按 5 秒（按秒计费，不能替客户多买秒数）；
//   - 素材 30 图 / 10 视频 / 10 音频，合计 ≤50；参考视频/音频各累计 ≤30 秒。
//
// 这组测试钉死四件最容易回退的事：
//  1. 计费**必须同时带 seconds 与 size**（漏 seconds = 4 秒片只收 1 秒的钱）；
//  2. 参考视频**不并入**计费秒数（上游对它不加价，并进去就是多收）；
//  3. 4K 显式请求本地 400，不静默回落 720P；
//  4. 请求体是 duration（整数）+ 小写 resolution + ratio + media 数组。

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKivoRegisteredInModelList(t *testing.T) {
	found := false
	for _, m := range ModelList {
		if m == kivoModel {
			found = true
		}
	}
	assert.True(t, found, "seedance-2.5-kivo 必须在 ModelList 里（否则「同步上游模型」会把它删掉）")

	upstream, err := upstreamModelFor(kivoModel)
	require.NoError(t, err)
	assert.Equal(t, "seedance-2.5-kivo", upstream, "公开名 == 上游 ID")
}

func TestKivoDurationBounds(t *testing.T) {
	cases := []struct {
		name    string
		req     relaycommon.TaskSubmitReq
		want    int
		wantRej bool
	}{
		{name: "未传默认 5 秒（按秒计费取最短档）", req: relaycommon.TaskSubmitReq{Model: kivoModel}, want: 5},
		{name: "显式 4 秒合法（下界）", req: relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 4}, want: 4},
		{name: "显式 30 秒合法（上界）", req: relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 30}, want: 30},
		{name: "低于 4 秒 400", req: relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 3}, wantRej: true},
		{name: "高于 30 秒 400", req: relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 31}, wantRej: true},
		{name: "seconds 字符串写法 12 秒", req: relaycommon.TaskSubmitReq{Model: kivoModel, Seconds: "12"}, want: 12},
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

func TestKivoResolutions(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"480P", "480P"},
		{"480", "480P"},
		{"720P", "720P"},
		{"1080p", "1080P"},
		{"", "720P"},   // 缺省与 ModelPrice 基准档同档
		{"2K", "720P"}, // 不认的写法 → 缺省（不 400，与全站口径一致）
	}
	for _, tc := range cases {
		req := relaycommon.TaskSubmitReq{Model: kivoModel, Resolution: tc.raw}
		assert.Equal(t, tc.want, resolveResolutionForModel(req, req.Model), "resolution=%q", tc.raw)
	}
}

// 4K 上游有档（¥1.80/秒）但本站不开卖：显式要 4K 必须 400。
// 静默回落 720P = 「客户要 4K、拿到 720P」。
func TestKivoExplicit4KRejected(t *testing.T) {
	for _, raw := range []string{"4K", "4k", "2160p"} {
		req := relaycommon.TaskSubmitReq{Model: kivoModel, Resolution: raw}
		if raw == "2160p" {
			// 2160p 不是我们识别的写法，沿用「非法档位落缺省」口径，不报错。
			require.Nil(t, validateKivoExplicitResolution(req), "resolution=%q", raw)
			continue
		}
		taskErr := validateKivoExplicitResolution(req)
		require.NotNil(t, taskErr, "resolution=%q 必须 400", raw)
		assert.Equal(t, 400, taskErr.StatusCode)
	}

	// metadata 里的 resolution 同样要拦（客户端两种写法都要过）。
	req := relaycommon.TaskSubmitReq{Model: kivoModel, Metadata: map[string]interface{}{"resolution": "4k"}}
	require.NotNil(t, validateKivoExplicitResolution(req))

	// 其它模型不受影响。
	require.Nil(t, validateKivoExplicitResolution(relaycommon.TaskSubmitReq{Model: hkWan3Model, Resolution: "4K"}))
}

func TestKivoRatioWhitelist(t *testing.T) {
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
		{"adaptive", "16:9"},
		{"auto", "16:9"},
		{"", "16:9"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, resolveRatio(relaycommon.TaskSubmitReq{Model: kivoModel, Ratio: tc.raw}), "ratio=%q", tc.raw)
	}
}

// 按秒 + 分辨率档：必须同时给 seconds 与 size。
func TestKivoBillingIsPerSecondByResolution(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{}

	billing := func(req relaycommon.TaskSubmitReq) map[string]float64 {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("task_request", req)
		return adaptor.EstimateBilling(c, &relaycommon.RelayInfo{OriginModelName: kivoModel})
	}

	got := billing(relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 10, Resolution: "480P"})
	require.NotNil(t, got)
	assert.Equal(t, float64(10), got["seconds"], "按秒计费必须带真实秒数")
	assert.InDelta(t, 1.0, got["size"], 1e-9, "480P 是最低价档 = 基准（倍率 1）")

	got = billing(relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 10, Resolution: "720P"})
	require.NotNil(t, got)
	assert.InDelta(t, 1.6, got["size"], 1e-9, "720P 倍率 = 0.40/0.25")

	got = billing(relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 10, Resolution: "1080P"})
	require.NotNil(t, got)
	assert.InDelta(t, 4.2, got["size"], 1e-9, "1080P 倍率 = 1.05/0.25")

	got = billing(relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 4})
	require.NotNil(t, got)
	assert.Equal(t, float64(4), got["seconds"], "没传分辨率也按真实秒数收")
	assert.InDelta(t, 1.6, got["size"], 1e-9, "没传分辨率 → 缺省 720P（1.6 倍）")
}

// 参考视频**不并入**计费秒数（上游 none/present 同价）。
func TestKivoReferenceVideoNotBilled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("task_request", relaycommon.TaskSubmitReq{Model: kivoModel, Duration: 10, Resolution: "720P"})
	c.Set(refVideoSecondsContextKey, 25)
	got := adaptor.EstimateBilling(c, &relaycommon.RelayInfo{OriginModelName: kivoModel})
	require.NotNil(t, got)
	assert.Equal(t, float64(10), got["seconds"], "参考视频 25 秒不能被并进来（并了就是多收 2.5 倍）")

	// 反向守卫：标准版仍然按「生成 + 参考视频」收（这条规则不能被 kivo 放开）。
	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	c2.Set("task_request", relaycommon.TaskSubmitReq{Model: videoModel, Duration: 10, Resolution: "720P"})
	c2.Set(refVideoSecondsContextKey, 5)
	got2 := adaptor.EstimateBilling(c2, &relaycommon.RelayInfo{OriginModelName: videoModel})
	require.NotNil(t, got2)
	assert.Equal(t, float64(15), got2["seconds"], "标准版口径不变：10 秒生成 + 5 秒参考 = 15 秒")
}

func TestKivoMediaContract(t *testing.T) {
	image := relaycommon.TaskMedia{Type: "reference_image", URL: "https://example.com/a.jpg"}
	video := relaycommon.TaskMedia{Type: "reference_video", URL: "https://example.com/a.mp4"}
	audio := relaycommon.TaskMedia{Type: "reference_audio", URL: "https://example.com/a.mp3"}

	require.NoError(t, validateMedia([]relaycommon.TaskMedia{image, video, audio}, kivoModel),
		"kivo 支持参考视频/音频，不能被标准版的老闸门拦掉")

	repeat := func(item relaycommon.TaskMedia, n int) []relaycommon.TaskMedia {
		out := make([]relaycommon.TaskMedia, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, item)
		}
		return out
	}

	require.NoError(t, validateMedia(repeat(image, kivoMaxReferenceImages), kivoModel), "30 张图是上限，必须通过")
	require.Error(t, validateMedia(repeat(image, kivoMaxReferenceImages+1), kivoModel), "31 张图必须本地 400")
	require.NoError(t, validateMedia(repeat(video, kivoMaxReferenceVideos), kivoModel), "10 段视频是上限")
	require.Error(t, validateMedia(repeat(video, kivoMaxReferenceVideos+1), kivoModel), "11 段视频必须本地 400")
	require.NoError(t, validateMedia(repeat(audio, kivoMaxReferenceAudios), kivoModel), "10 段音频是上限")
	require.Error(t, validateMedia(repeat(audio, kivoMaxReferenceAudios+1), kivoModel), "11 段音频必须本地 400")

	// 合计上限 50（30 图 + 10 视频 + 10 音频正好 50）。
	all := append(append(repeat(image, kivoMaxReferenceImages), repeat(video, kivoMaxReferenceVideos)...), repeat(audio, kivoMaxReferenceAudios)...)
	require.Len(t, all, kivoMaxTotalMedia)
	require.NoError(t, validateMedia(all, kivoModel), "50 项是上限，必须通过")
	require.Error(t, validateMedia(append(all, image), kivoModel), "51 项必须本地 400")

	// 老闸门不能被 kivo 放开：标准版仍然只收参考图。
	require.Error(t, validateMedia([]relaycommon.TaskMedia{video}, videoModel))
}

// 请求体：duration（整数）+ 小写 resolution + ratio + media 数组。
func TestKivoRequestBodyShape(t *testing.T) {
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:      kivoModel,
		Prompt:     "保留参考图中的桌面构图，镜头缓慢靠近杯子",
		Duration:   8,
		Resolution: "1080P",
		Ratio:      "9:16",
		Images:     []string{"https://example.com/a.jpg"},
		Videos:     []string{"https://example.com/a.mp4"},
		Audios:     []string{"https://example.com/a.mp3"},
	})
	require.NoError(t, err)

	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, "seedance-2.5-kivo", parsed["model"], "公开名 == 上游 ID")
	assert.Equal(t, float64(8), parsed["duration"], "时长字段是 duration（整数），不是 seconds")
	assert.NotContains(t, parsed, "seconds")
	assert.Equal(t, "1080p", parsed["resolution"], "分辨率按下发小写")
	assert.Equal(t, "9:16", parsed["ratio"])
	assert.NotContains(t, parsed, "image_urls", "kivo 收 media 数组，不收 image_urls")
	assert.NotContains(t, parsed, "size")

	media, ok := parsed["media"].([]interface{})
	require.True(t, ok, "素材必须走 media 数组")
	require.Len(t, media, 3)
}

// 基价落库口径：480P（最低价档）基准 ¥0.25/秒，内部按 USD 等值（÷7.3）存储。
func TestKivoDefaultPrice(t *testing.T) {
	price, ok := ratio_setting.GetDefaultModelPriceMap()["seedance-2.5-kivo"]
	require.True(t, ok, "defaultModelPrice 必须配 seedance-2.5-kivo，否则查不到价会静默免单")
	assert.InDelta(t, 0.25/7.3, price, 1e-12)
}

// 基准档 = 480P（最低价），倍率向上乘：720P 1.6、1080P 4.2。
// 反了就是「标 ¥0.25 收 ¥0.40」的静默错价。
func TestKivoResolutionRatiosUseCheapestTierAsBase(t *testing.T) {
	require.InDelta(t, 1.0, resolutionRatioForModel(kivoModel, "480P"), 1e-9)
	require.InDelta(t, 1.6, resolutionRatioForModel(kivoModel, "720P"), 1e-9)
	require.InDelta(t, 4.2, resolutionRatioForModel(kivoModel, "1080P"), 1e-9)
}
