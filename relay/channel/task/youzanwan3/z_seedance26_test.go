package youzanwan3

// ════════════════════════════════════════════════════════════════════════════
// z-seedance-2.6（有赞 Wan3，type=63）2026-12-19 接入
// ════════════════════════════════════════════════════════════════════════════
//
// 上游 /api/pricing 原文（2026-12-19 实查）：
//
//	「Kivo Seedance 2.6 Flash，720P、1080P，4–30 秒。最多 10 张图、5 段视频、
//	 5 段音频。按成片与参考视频合计秒数计费。」
//	billing_expr：
//	  720p  none    : 0.079 × output_seconds
//	  720p  present : 0.079 × (output_seconds + input_video_seconds)
//	  1080p none    : 0.354 × output_seconds
//	  1080p present : 0.354 × (output_seconds + input_video_seconds)
//
// 对外定价与 seedance-2.6-m3 相同（用户 2026-12-19「定价一样」）：
// 720P ¥0.20/秒、1080P ¥0.50/秒；参考视频秒数并入计费（与上游 present 同构）。
//
// 对外名 z-seedance-2.6，上游真名 o-seedance-2.6-flash（2026-12-23 替换旧
// z-seedance-2.6-flash：旧 ID 已从有赞目录下架）。
// 映射由本 adaptor 的 upstreamModelFor 负责，渠道不应再配 model_mapping ——
// 重复映射会让 BuildRequestBody 把 req.Model 换成上游名后再映射一次（2026-12-21 故障）。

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

func TestZSeedance26Registered(t *testing.T) {
	registered := make(map[string]bool, len(ModelList))
	for _, m := range ModelList {
		registered[m] = true
	}
	assert.True(t, registered[zSeedance26Model], "必须在 ModelList 里")

	upstream, err := upstreamModelFor(zSeedance26Model)
	require.NoError(t, err)
	assert.Equal(t, zSeedance26UpstreamModel, upstream, "对外去 flash 的名字映射到上游真实 ID")
	assert.False(t, constant.IsTaskPerCallModel(zSeedance26Model),
		"按秒 + 分辨率分档，不能进 TaskPerCallModels")

	// 渠道 model_mapping 若把对外名映射成上游名，BuildRequestBody 会拿上游名再映射一次；
	// 这里必须幂等放行，否则报 unsupported Youzan Wan3 model "o-seedance-2.6-flash"。
	idempotent, err := upstreamModelFor(zSeedance26UpstreamModel)
	require.NoError(t, err, "上游真名再映射一次不能报错")
	assert.Equal(t, zSeedance26UpstreamModel, idempotent)

	// 同理，请求体分支判断（isZSeedance26Model）也要认上游真名，否则会掉进
	// wan3.0-video 默认请求体（seconds 字符串 + 大写分辨率），上游档位对不上。
	assert.True(t, isZSeedance26Model(zSeedance26UpstreamModel), "上游真名也要走 z-seedance-2.6 分支")
}

func TestZSeedance26DefaultPrice(t *testing.T) {
	prices := ratio_setting.GetDefaultModelPriceMap()
	price, ok := prices[zSeedance26Model]
	require.True(t, ok)
	assert.InDelta(t, 0.20/7.3, price, 1e-12, "基准档 720P ¥0.20/秒")
}

func TestZSeedance26Duration(t *testing.T) {
	cases := []struct {
		name    string
		req     relaycommon.TaskSubmitReq
		want    int
		wantRej bool
	}{
		{name: "未传默认 5 秒", req: relaycommon.TaskSubmitReq{Model: zSeedance26Model}, want: 5},
		{name: "下界 4 秒", req: relaycommon.TaskSubmitReq{Model: zSeedance26Model, Duration: 4}, want: 4},
		{name: "上界 30 秒", req: relaycommon.TaskSubmitReq{Model: zSeedance26Model, Duration: 30}, want: 30},
		{name: "3 秒 400", req: relaycommon.TaskSubmitReq{Model: zSeedance26Model, Duration: 3}, wantRej: true},
		{name: "31 秒 400", req: relaycommon.TaskSubmitReq{Model: zSeedance26Model, Duration: 31}, wantRej: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantRej {
				require.NotNil(t, validateExplicitDurationForModel(tc.req), "越界时长必须 400，不能夹紧")
				return
			}
			require.Nil(t, validateExplicitDurationForModel(tc.req))
			got := resolveDurationForModel(tc.req, zSeedance26Model)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestZSeedance26Resolution(t *testing.T) {
	for _, raw := range []string{"720p", "720P", "1080p", "1080P"} {
		got := resolveResolutionForModel(relaycommon.TaskSubmitReq{Resolution: raw}, zSeedance26Model)
		assert.Equal(t, normalizeResolution(raw), got, "raw=%q", raw)
	}
	// 未传 → 720P（最低价档，收的价 = 上游执行档）
	assert.Equal(t, "720P",
		resolveResolutionForModel(relaycommon.TaskSubmitReq{}, zSeedance26Model))

	// 显式 480P / 4K 必须 400，不能静默降到 720P。
	for _, raw := range []string{"480p", "4k", "2k"} {
		req := relaycommon.TaskSubmitReq{Model: zSeedance26Model, Resolution: raw}
		require.NotNil(t, validateZSeedance26ExplicitResolution(req), "raw=%q 必须 400", raw)
	}
	for _, raw := range []string{"720P", "1080P"} {
		req := relaycommon.TaskSubmitReq{Model: zSeedance26Model, Resolution: raw}
		require.Nil(t, validateZSeedance26ExplicitResolution(req), "raw=%q 应放行", raw)
	}

	// 倍率：基准 720P 1.0；1080P = 0.50 / 0.20 = 2.5。
	assert.InDelta(t, 1.0, resolutionRatioForModel(zSeedance26Model, "720P"), 1e-9)
	assert.InDelta(t, 2.5, resolutionRatioForModel(zSeedance26Model, "1080P"), 1e-9)
}

// 计费：按秒 × 分辨率档，**参考视频秒数并入**（上游 present 口径）。
func TestZSeedance26Billing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{}

	billing := func(resolution string, duration, refSeconds int) map[string]float64 {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("task_request", relaycommon.TaskSubmitReq{
			Model: zSeedance26Model, Resolution: resolution, Duration: duration,
		})
		if refSeconds > 0 {
			c.Set(refVideoSecondsContextKey, refSeconds)
		}
		return adaptor.EstimateBilling(c, &relaycommon.RelayInfo{OriginModelName: zSeedance26Model})
	}

	got := billing("720P", 10, 0)
	require.Len(t, got, 2, "按秒档必须同时给 seconds 与 size")
	assert.InDelta(t, float64(10), got["seconds"], 1e-9)
	assert.InDelta(t, 1.0, got["size"], 1e-9)

	got = billing("1080P", 10, 0)
	assert.InDelta(t, float64(10), got["seconds"], 1e-9)
	assert.InDelta(t, 2.5, got["size"], 1e-9)

	// 10 秒生成 + 5 秒参考 = 计费 15 秒（不是只按 10 秒）。
	got = billing("720P", 10, 5)
	assert.InDelta(t, float64(15), got["seconds"], 1e-9)
}

func TestZSeedance26MediaLimits(t *testing.T) {
	build := func(n int, kind string) []relaycommon.TaskMedia {
		items := make([]relaycommon.TaskMedia, 0, n)
		for i := 0; i < n; i++ {
			items = append(items, relaycommon.TaskMedia{Type: kind, URL: "https://e.com/" + itoaTestMedia(i) + ".bin"})
		}
		return items
	}

	require.NoError(t, validateMedia(build(10, "reference_image"), zSeedance26Model), "10 张图是上限")
	require.Error(t, validateMedia(build(11, "reference_image"), zSeedance26Model), "11 张图必须 400")

	require.NoError(t, validateMedia(build(5, "reference_video"), zSeedance26Model), "5 段视频是上限")
	require.Error(t, validateMedia(build(6, "reference_video"), zSeedance26Model), "6 段视频必须 400")

	require.NoError(t, validateMedia(build(5, "reference_audio"), zSeedance26Model), "5 段音频是上限")
	require.Error(t, validateMedia(build(6, "reference_audio"), zSeedance26Model), "6 段音频必须 400")

	// 参考视频/音频必须放行（默认标准版会拒），这是本模型的核心能力。
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{
		{Type: "reference_image", URL: "https://e.com/a.png"},
		{Type: "reference_video", URL: "https://e.com/v.mp4"},
		{Type: "reference_audio", URL: "https://e.com/a.mp3"},
	}, zSeedance26Model))
}

// 有参考视频时生成时长不设 15 秒上限（上游允许 4–30 秒带参考）。
func TestZSeedance26ReferenceVideoGenerationSeconds(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("task_request", relaycommon.TaskSubmitReq{Model: zSeedance26Model, Duration: 30})
	media := []relaycommon.TaskMedia{{Type: "reference_video", URL: "https://e.com/v.mp4"}}
	require.Nil(t, validateGenerationSecondsWithReferenceVideo(c, media, 30),
		"30 秒带参考视频必须放行（上游 4–30 秒）")
}

func itoaTestMedia(v int) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	digitsOut := make([]byte, 0, 4)
	for v > 0 {
		digitsOut = append([]byte{digits[v%10]}, digitsOut...)
		v /= 10
	}
	return string(digitsOut)
}

// 请求体契约（2026-12-19 审查补齐）：上游 SD2.6 / kivo 家族同形，
// duration（整数）+ **小写** resolution（上游 billing_usage_schema 的 enum 是
// 720p / 1080p）+ ratio + media 数组。
//
// 审查前该模型没有在 buildRequestBodyWithOptions 的 switch 里登记，掉进
// wan3.0-video 的默认体：seconds（字符串）+ **大写** "720P" —— 上游档位枚举
// 只认小写，等于「提交即 unmatched / 拒单」。
func TestZSeedance26RequestBodyShape(t *testing.T) {
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:      zSeedance26Model,
		Prompt:     "镜头缓慢推近",
		Duration:   10,
		Resolution: "1080P",
		Ratio:      "9:16",
		Images:     []string{"https://example.com/a.jpg"},
		Videos:     []string{"https://example.com/a.mp4"},
		Audios:     []string{"https://example.com/a.mp3"},
	})
	require.NoError(t, err)

	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, zSeedance26UpstreamModel, parsed["model"], "下发上游的 model 必须是上游真实 ID")
	assert.Equal(t, float64(10), parsed["duration"], "时长字段必须是 duration（整数），不是 seconds")
	assert.NotContains(t, parsed, "seconds", "旧 wan3.0-video 的 seconds 字段不得出现")
	assert.Equal(t, "1080p", parsed["resolution"], "resolution 必须下发小写（上游 enum: 720p/1080p）")
	assert.Equal(t, "9:16", parsed["ratio"])

	media, ok := parsed["media"].([]interface{})
	require.True(t, ok, "素材走 media 数组")
	require.Len(t, media, 3, "参考图/视频/音频都应并入 media")
}

// 渠道 model_mapping 把对外名映射成上游真名后，BuildRequestBody 会拿上游名
// 进 buildRequestBodyWithOptions —— 请求体契约必须与对外名完全一致，
// 不能掉进 wan3.0-video 的默认体（seconds 字符串 + 大写分辨率）。
func TestZSeedance26RequestBodyShapeWithUpstreamName(t *testing.T) {
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:      zSeedance26UpstreamModel,
		Prompt:     "镜头缓慢推近",
		Duration:   10,
		Resolution: "1080P",
		Ratio:      "9:16",
	})
	require.NoError(t, err)

	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, zSeedance26UpstreamModel, parsed["model"])
	assert.Equal(t, float64(10), parsed["duration"], "上游名也要走 duration 契约")
	assert.NotContains(t, parsed, "seconds")
	assert.Equal(t, "1080p", parsed["resolution"], "上游名也要下发小写分辨率")
}

// 画幅：SD2.6 与 SD2.5 同六档、缺省 16:9；不能落到全站默认 adaptive
// （kivo 的注释写明 SD2.5 家族不收 adaptive 写法）。
func TestZSeedance26DefaultRatioIs16x9(t *testing.T) {
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:    zSeedance26Model,
		Prompt:   "p",
		Duration: 5,
	})
	require.NoError(t, err)
	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, "16:9", parsed["ratio"], "缺省画幅应为 16:9")
	assert.Equal(t, "720p", parsed["resolution"], "缺省档位 720P 也必须以小写下发")
}

// 顶层 videos / audios 数组（上游文档写法）必须并入 media；不并入 = 静默丢素材。
func TestZSeedance26MergesTopLevelVideoAudio(t *testing.T) {
	media, err := buildMedia(relaycommon.TaskSubmitReq{
		Model:  zSeedance26Model,
		Prompt: "p",
		Videos: []string{"https://example.com/v.mp4"},
		Audios: []string{"https://example.com/a.mp3"},
	})
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, item := range media {
		seen[item.Type] = true
	}
	assert.True(t, seen["reference_video"], "顶层 videos 不得被静默丢弃")
	assert.True(t, seen["reference_audio"], "顶层 audios 不得被静默丢弃")
}

// size 传的是档位写法（"720P"）时必须放行。
//
// 2026-12-21 生产故障：ArcReel 对 seedance2.5-特惠 发 wan3 体
// size="720P"，特惠常驻改派到 z-seedance-2.6 后被
// validateZSeedance26ExplicitResolution 当成像素尺寸解析 → 400
// 「分辨率 "720P" 不受支持：该模型只提供 720P / 1080P」自相矛盾。
// resolveResolutionForModel 本来就认 size 档位写法，校验必须同口径。
func TestZSeedance26SizeAcceptsTierNotation(t *testing.T) {
	pass := []relaycommon.TaskSubmitReq{
		{Model: zSeedance26Model, Size: "720P"},
		{Model: zSeedance26Model, Size: "1080P"},
		{Model: zSeedance26Model, Size: "1080x1920"},
		{Model: zSeedance26Model, Size: "1920x1080"},
		{Model: zSeedance26Model, Size: "720P", Metadata: map[string]interface{}{"size": "720P"}},
	}
	for _, req := range pass {
		require.Nil(t, validateZSeedance26ExplicitResolution(req),
			"size=%q 应放行（档位写法与像素尺寸同口径）", req.Size)
	}

	reject := []relaycommon.TaskSubmitReq{
		{Model: zSeedance26Model, Size: "480P"},
		{Model: zSeedance26Model, Size: "4K"},
		{Model: zSeedance26Model, Size: "640x480"},
		{Model: zSeedance26Model, Size: "720P", Metadata: map[string]interface{}{"size": "480P"}},
	}
	for _, req := range reject {
		require.NotNil(t, validateZSeedance26ExplicitResolution(req),
			"size=%q 应 400（上游没有对应档位，不能静默改档）", req.Size)
	}

	// 解析链路也要能推出档位：buildKivoRequestBody 走 resolveResolutionForModel。
	got := resolveResolutionForModel(relaycommon.TaskSubmitReq{
		Model: zSeedance26Model, Size: "1080P",
	}, zSeedance26Model)
	assert.Equal(t, "1080P", got, "size 档位写法也要能推出发下档位")
}
