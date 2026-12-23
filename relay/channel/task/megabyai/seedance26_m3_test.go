package megabyai

// ════════════════════════════════════════════════════════════════════════════
// seedance-2.6-m3（对外名）→ 上游 seedance-2.6-flash-m3（2026-12-19 接入 MegaAI）
// ════════════════════════════════════════════════════════════════════════════
//
// 上游目录原文（/api/pricing）：720p / 1080p、4–30 秒、最多 10 图 / 5 视频 / 5 音频，
// **按输出秒数计费**；且**参考视频会改变单价**：
//
//	720p  无参考视频 ¥0.16/秒、带参考视频 ¥0.32/秒（2026-12-23 上游改价；旧 0.10/0.19）
//	1080p 无参考视频 ¥0.40/秒、带参考视频 ¥0.78/秒（未变）
//
// 用户 2026-12-23 口径：对外各档 **+¥0.05/秒**（旧口径 +¥0.10 作废）；
// 对外名仍去 flash（`seedance-2.6-m3`）：
//
//	720p  0.21 / 0.37
//	1080p 0.45 / 0.83（元/秒）
//
// 基准价（720p 无参考 0.21）落在 defaultModelPrice；其余三档由这里的倍率乘上去
// （目标价 ÷ 0.21 = 1.0 / 1.7619 / 2.1429 / 3.9524）。

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedance26M3Capabilities(t *testing.T) {
	caps := capabilityFor(Seedance26M3Model)

	assert.Equal(t, []string{"720p", "1080p"}, caps.Resolutions,
		"上游只有 720p/1080p 两档；480p 必须本地拒")
	assert.Equal(t, "720p", caps.defaultResolution(),
		"未指定分辨率时下发最低价档 720p（收的价必须等于上游执行档）")
	require.Equal(t, 10, caps.MaxImages)
	require.Equal(t, 5, caps.MaxVideos)
	require.Equal(t, 5, caps.MaxAudios)
	require.Equal(t, 4, caps.MinSeconds)
	require.Equal(t, 30, caps.MaxSeconds)
}

// 上游 2.6 是独立的按秒商品：必须走统一参数契约、必须按秒、必须登记到上游映射。
func TestSeedance26M3BillingCategory(t *testing.T) {
	require.True(t, megabyaiUnifiedContractModels[Seedance26M3Model],
		"必须走统一参数契约，否则参考图/分辨率/时长都不会被翻译")
	require.False(t, megabyaiResolutionTierModels[Seedance26M3Model],
		"按秒档走 megabyaiPerSecondModels，不进按次+分辨率档集合")
	require.True(t, megabyaiPerSecondModels[Seedance26M3Model],
		"上游按输出秒计费，必须返回 seconds")
	require.Equal(t, Seedance26M3UpstreamModel, megabyaiUpstreamModels[Seedance26M3Model],
		"对外名去掉了 flash，上游名必须显式映射，否则上游 404")
}

func TestSeedance26M3Listed(t *testing.T) {
	listed := map[string]bool{}
	for _, model := range (&TaskAdaptor{}).GetModelList() {
		listed[model] = true
	}
	require.True(t, listed[Seedance26M3Model], "新模型必须在渠道模型清单里")
	require.False(t, listed[Seedance26M3UpstreamModel],
		"带 flash 的上游名不能出现在对客模型清单里")
}

// 四档计费：size 倍率 = 对外秒价 ÷ 基准价（720p 无参考 ¥0.20/秒），seconds = 输出秒数。
func TestSeedance26M3BillingFourTiers(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		wantSize   float64
		wantSecond float64
	}{
		{
			name:       "720p 无参考视频",
			raw:        `{"model":"seedance-2.6-m3","prompt":"p","resolution":"720p","duration":10}`,
			wantSize:   1.0,
			wantSecond: 10,
		},
		{
			name: "720p 带参考视频",
			raw: `{"model":"seedance-2.6-m3","prompt":"p","resolution":"720p","duration":10,` +
				`"media":[{"type":"reference_video","url":"https://e.com/v.mp4"}]}`,
			wantSize:   0.37 / 0.21,
			wantSecond: 10,
		},
		{
			name:       "1080p 无参考视频",
			raw:        `{"model":"seedance-2.6-m3","prompt":"p","resolution":"1080p","duration":30}`,
			wantSize:   0.45 / 0.21,
			wantSecond: 30,
		},
		{
			name: "1080p 带参考视频",
			raw: `{"model":"seedance-2.6-m3","prompt":"p","resolution":"1080p","duration":30,` +
				`"media":[{"type":"reference_video","url":"https://e.com/v.mp4"}]}`,
			wantSize:   0.83 / 0.21,
			wantSecond: 30,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runChainWithModel(t, tc.raw, Seedance26M3Model, "")
			require.Nil(t, result.taskErr, "应通过入口校验: %+v", result.taskErr)
			require.Len(t, result.ratios, 2, "按秒档必须同时给 size 与 seconds")
			assert.InDelta(t, tc.wantSize, result.ratios["size"], 1e-9)
			assert.InDelta(t, tc.wantSecond, result.ratios["seconds"], 1e-9)
			assert.Equal(t, Seedance26M3UpstreamModel, result.body["model"],
				"下发上游的是带 flash 的真实商品名")
		})
	}
}

// 缺时长必须 400：按秒计费拿不到秒数就是静默错价（少收或被我们编的默认值多收）。
func TestSeedance26M3RequiresDuration(t *testing.T) {
	result := runChainWithModel(t, `{"model":"seedance-2.6-m3","prompt":"p","resolution":"720p"}`,
		Seedance26M3Model, "")
	require.NotNil(t, result.taskErr)
	assert.Equal(t, "invalid_duration", result.taskErr.Code)
	assert.Contains(t, result.taskErr.Message, "duration is required")
}

func TestSeedance26M3GateFailsLoud(t *testing.T) {
	bad := []struct {
		name string
		raw  string
		code string
	}{
		{
			name: "480p 不支持",
			raw:  `{"model":"seedance-2.6-m3","prompt":"p","resolution":"480p","duration":10}`,
			code: "invalid_resolution",
		},
		{
			name: "3 秒越界",
			raw:  `{"model":"seedance-2.6-m3","prompt":"p","duration":3}`,
			code: "invalid_duration",
		},
		{
			name: "31 秒越界",
			raw:  `{"model":"seedance-2.6-m3","prompt":"p","duration":31}`,
			code: "invalid_duration",
		},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			result := runChainWithModel(t, tc.raw, Seedance26M3Model, "")
			require.NotNil(t, result.taskErr, "必须本地拒绝，不能静默改档")
			assert.Equal(t, tc.code, result.taskErr.Code)
		})
	}
}

func TestSeedance26M3MediaLimits(t *testing.T) {
	caps := capabilityFor(Seedance26M3Model)
	build := func(n int, kind string) relaycommon.TaskSubmitReq {
		items := make([]relaycommon.TaskMedia, 0, n)
		for i := 0; i < n; i++ {
			items = append(items, relaycommon.TaskMedia{Type: kind, URL: "https://e.com/" + itoaTest(i) + ".bin"})
		}
		return relaycommon.TaskSubmitReq{Media: items}
	}

	if _, _, _, err := buildMegabyaiMedia(build(10, "reference_image"), caps); err != nil {
		t.Fatalf("10 张参考图是上限，应通过: %v", err)
	}
	_, _, _, err := buildMegabyaiMedia(build(11, "reference_image"), caps)
	require.Error(t, err, "11 张参考图超出上限 10")

	if _, _, _, err := buildMegabyaiMedia(build(5, "reference_video"), caps); err != nil {
		t.Fatalf("5 个参考视频是上限，应通过: %v", err)
	}
	_, _, _, err = buildMegabyaiMedia(build(6, "reference_video"), caps)
	require.Error(t, err, "6 个参考视频超出上限 5")

	_, _, _, err = buildMegabyaiMedia(build(6, "reference_audio"), caps)
	require.Error(t, err, "6 段参考音频超出上限 5")
}

// 促销族 2.5 特惠改派 z-seedance-2.6 失败后兜底重发到 m3 时，请求体由本渠道统一合同解析。
// 这条测试锁住「z-seedance 改派后的 body 形状（顶层 duration/resolution/ratio + metadata.input.media +
// 顶层 videos/audios）→ m3 上游统一参数」的兼容性：resolution 大小写归一、素材不丢、比例不丢。
func TestSeedance26M3AcceptsZSeedanceFallbackShape(t *testing.T) {
	raw := `{"model":"seedance-2.6-m3","prompt":"一只猫","seconds":"10","duration":10,` +
		`"resolution":"720P","ratio":"21:9",` +
		`"audios":["https://e.com/a.mp3"],` +
		`"metadata":{"input":{"media":[` +
		`{"type":"reference_image","url":"https://e.com/a.png"},` +
		`{"type":"reference_video","url":"https://e.com/v.mp4"}]}}}`
	result := runChainWithModel(t, raw, Seedance26M3Model, "")
	require.Nil(t, result.taskErr, "m3 必须能接住 z-seedance-2.6 的改派请求形状: %+v", result.taskErr)
	assert.Equal(t, Seedance26M3UpstreamModel, result.body["model"])
	assert.Equal(t, float64(10), result.body["duration"])
	assert.Equal(t, "720p", result.body["resolution"])
	assert.Equal(t, "21:9", result.body["ratio"])
	assert.Len(t, result.body["referenceImages"], 1)
	assert.Len(t, result.body["referenceVideos"], 1)
	assert.Len(t, result.body["referenceAudios"], 1)
	for _, forbidden := range []string{"seconds", "size", "media", "metadata"} {
		assert.NotContains(t, result.body, forbidden, "统一合同不能透传旧字段 %s", forbidden)
	}
}

// seedance-2.6-flash-m1（2026-12-23 接入，对外名 = 上游名，保留 flash）
//
// 上游秒价 480p 0.09 / 720p 0.15 / 1080p 0.40（参考视频**不改单价**），
// 对外各档 +¥0.05/秒 → 0.14 / 0.20 / 0.45，基准 480p。
func TestSeedance26FlashM1Capabilities(t *testing.T) {
	caps := capabilityFor(Seedance26FlashM1Model)

	assert.Equal(t, []string{"480p", "720p", "1080p"}, caps.Resolutions)
	assert.Equal(t, "480p", caps.defaultResolution(),
		"未指定时下发最低价档 480p：留空会让上游按 720p 出片，我们却只收 480p 的钱")
	require.Equal(t, 10, caps.MaxImages)
	require.Equal(t, 5, caps.MaxVideos)
	require.Equal(t, 5, caps.MaxAudios)
	require.Equal(t, 4, caps.MinSeconds)
	require.Equal(t, 30, caps.MaxSeconds)
	require.Empty(t, caps.RefVideoSizeRatios,
		"上游参考视频不改单价，只并入秒数：不配 RefVideoSizeRatios")
}

func TestSeedance26FlashM1BillingCategory(t *testing.T) {
	require.True(t, megabyaiPerSecondModels[Seedance26FlashM1Model], "按秒 + 分辨率档")
	require.True(t, megabyaiRefVideoSecondsBilledModels[Seedance26FlashM1Model],
		"上游「计费时长 = 生成时长 + 参考视频总时长」")
	require.False(t, megabyaiResolutionTierModels[Seedance26FlashM1Model],
		"不是按次 + 分辨率档")
	require.Equal(t, Seedance26FlashM1Model, megabyaiUpstreamModels[Seedance26FlashM1Model],
		"对外名保留 flash = 上游名，恒等映射")
}

func TestSeedance26FlashM1BillingThreeTiers(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		wantSize   float64
		wantSecond float64
	}{
		{name: "480p", raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","resolution":"480p","duration":10}`, wantSize: 1.0, wantSecond: 10},
		{name: "720p", raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","resolution":"720p","duration":10}`, wantSize: 0.20 / 0.14, wantSecond: 10},
		{name: "1080p", raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","resolution":"1080p","duration":30}`, wantSize: 0.45 / 0.14, wantSecond: 30},
		{
			name: "720p 带参考视频（单价不变，秒数并入靠探测）",
			raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","resolution":"720p","duration":10,` +
				`"referenceVideos":["https://e.com/v.mp4"]}`,
			wantSize:   0.20 / 0.14,
			wantSecond: 10,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runChainWithModel(t, tc.raw, Seedance26FlashM1Model, "")
			require.Nil(t, result.taskErr, "应通过入口校验: %+v", result.taskErr)
			require.Len(t, result.ratios, 2, "按秒档必须同时给 size 与 seconds")
			assert.InDelta(t, tc.wantSize, result.ratios["size"], 1e-9)
			assert.InDelta(t, tc.wantSecond, result.ratios["seconds"], 1e-9)
			assert.Equal(t, Seedance26FlashM1Model, result.body["model"])
		})
	}
}

func TestSeedance26FlashM1GateFailsLoud(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		code string
	}{
		{name: "4k 不支持", raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","resolution":"4k","duration":10}`, code: "invalid_resolution"},
		{name: "3 秒越界", raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","duration":3}`, code: "invalid_duration"},
		{name: "31 秒越界", raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","duration":31}`, code: "invalid_duration"},
		{name: "11 张图超限", raw: `{"model":"seedance-2.6-flash-m1","prompt":"p","duration":10,"metadata":{"input":{"media":[` +
			`{"type":"reference_image","url":"https://e.com/1.png"},{"type":"reference_image","url":"https://e.com/2.png"},` +
			`{"type":"reference_image","url":"https://e.com/3.png"},{"type":"reference_image","url":"https://e.com/4.png"},` +
			`{"type":"reference_image","url":"https://e.com/5.png"},{"type":"reference_image","url":"https://e.com/6.png"},` +
			`{"type":"reference_image","url":"https://e.com/7.png"},{"type":"reference_image","url":"https://e.com/8.png"},` +
			`{"type":"reference_image","url":"https://e.com/9.png"},{"type":"reference_image","url":"https://e.com/10.png"},` +
			`{"type":"reference_image","url":"https://e.com/11.png"}]}}}`, code: "invalid_input_reference"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runChainWithModel(t, tc.raw, Seedance26FlashM1Model, "")
			require.NotNil(t, result.taskErr, "必须本地拒绝，不能静默改档")
			assert.Equal(t, tc.code, result.taskErr.Code)
		})
	}
}

func TestSeedance26FlashM1Listed(t *testing.T) {
	listed := map[string]bool{}
	for _, model := range (&TaskAdaptor{}).GetModelList() {
		listed[model] = true
	}
	require.True(t, listed[Seedance26FlashM1Model], "新模型必须在渠道模型清单里")
}

// ════════════════════════════════════════════════════════════════════════════
// 聚合商品 seedance-2.6-flash（2026-12-23）
//
//	优先 m1（成本低、支持 480p）→ 失败兜底 m3（贵档）
//	对客定价按**贵的 m3**：720p 0.21/0.37、1080p 0.45/0.83；480p 沿用 m1 的 0.14
//
// ════════════════════════════════════════════════════════════════════════════
func TestSeedance26FlashAggregateCapsAndPricing(t *testing.T) {
	caps := capabilityFor(Seedance26FlashModel)

	assert.Equal(t, []string{"480p", "720p", "1080p"}, caps.Resolutions)
	assert.Equal(t, "480p", caps.defaultResolution(), "缺省下发最低价档")
	require.Equal(t, 10, caps.MaxImages)
	require.Equal(t, 5, caps.MaxVideos)
	require.Equal(t, 5, caps.MaxAudios)
	require.Equal(t, 4, caps.MinSeconds)
	require.Equal(t, 30, caps.MaxSeconds)

	// 基准 = 480p 0.14；720p / 1080p 用**贵档 m3** 的对外价（0.21 / 0.45）。
	assert.InDelta(t, 1.0, caps.SizeRatios["480p"], 1e-12)
	assert.InDelta(t, 0.21/0.14, caps.SizeRatios["720p"], 1e-12)
	assert.InDelta(t, 0.45/0.14, caps.SizeRatios["1080p"], 1e-12)
	// 带参考视频：480p 与 m1 同价（不变），720p/1080p 取 m3 的带参考价。
	assert.InDelta(t, 1.0, caps.RefVideoSizeRatios["480p"], 1e-12)
	assert.InDelta(t, 0.37/0.14, caps.RefVideoSizeRatios["720p"], 1e-12)
	assert.InDelta(t, 0.83/0.14, caps.RefVideoSizeRatios["1080p"], 1e-12)
}

func TestSeedance26FlashAggregateMapsToCheapTier(t *testing.T) {
	require.True(t, megabyaiPerSecondModels[Seedance26FlashModel], "按秒 + 分辨率档")
	require.True(t, megabyaiRefVideoSecondsBilledModels[Seedance26FlashModel],
		"计费秒数跟 m1 走（含参考视频），否则长参考视频单会倒挂")
	require.True(t, megabyaiUnifiedContractModels[Seedance26FlashModel], "走统一参数契约")
	require.Equal(t, Seedance26FlashM1Model, megabyaiUpstreamModels[Seedance26FlashModel],
		"必须映射到便宜的 m1；上游那个同名的 seedance-2.6-flash 更贵，恒等映射会白烧差价")
}

func TestSeedance26FlashAggregateBillingTiers(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantSize float64
		wantRes  string
	}{
		{name: "480p", raw: `{"model":"seedance-2.6-flash","prompt":"p","resolution":"480p","duration":5}`, wantSize: 1.0, wantRes: "480p"},
		{name: "720p", raw: `{"model":"seedance-2.6-flash","prompt":"p","resolution":"720p","duration":5}`, wantSize: 0.21 / 0.14, wantRes: "720p"},
		{name: "1080p", raw: `{"model":"seedance-2.6-flash","prompt":"p","resolution":"1080p","duration":5}`, wantSize: 0.45 / 0.14, wantRes: "1080p"},
		{name: "未指定 → 显式 480p", raw: `{"model":"seedance-2.6-flash","prompt":"p","duration":5}`, wantSize: 1.0, wantRes: "480p"},
		// 「带参考视频」的 0.37 倍率要有真实 MP4 才走得到（validate 会 fail-loud 探测
		// 参考视频秒数），这里不造外网素材；该路径由
		// TestM1ReferenceVideoSecondsProbedIntoBilling 用本地 httptest 覆盖，
		// 倍率值本身由 TestSeedance26FlashAggregateCapsAndPricing 锁定。
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runChainWithModel(t, tc.raw, Seedance26FlashModel, "")
			require.Nil(t, result.taskErr, "应通过入口校验: %+v", result.taskErr)
			assert.InDelta(t, tc.wantSize, result.ratios["size"], 1e-9)
			assert.InDelta(t, float64(5), result.ratios["seconds"], 1e-9)
			assert.Equal(t, Seedance26FlashM1Model, result.body["model"],
				"实际下发给上游的是便宜的 m1")
			assert.Equal(t, tc.wantRes, result.body["resolution"],
				"下发档位必须与计费档位同源（显式写死，不留空给上游自选）")
		})
	}
}

func TestSeedance26FlashAggregateGateFailsLoud(t *testing.T) {
	for _, tc := range []struct{ name, raw, code string }{
		{name: "4k 不支持", raw: `{"model":"seedance-2.6-flash","prompt":"p","resolution":"4k","duration":5}`, code: "invalid_resolution"},
		{name: "3 秒越界", raw: `{"model":"seedance-2.6-flash","prompt":"p","duration":3}`, code: "invalid_duration"},
		{name: "6 段参考视频超限", raw: `{"model":"seedance-2.6-flash","prompt":"p","duration":5,"metadata":{"input":{"media":[` +
			`{"type":"reference_video","url":"https://e.com/1.mp4"},{"type":"reference_video","url":"https://e.com/2.mp4"},` +
			`{"type":"reference_video","url":"https://e.com/3.mp4"},{"type":"reference_video","url":"https://e.com/4.mp4"},` +
			`{"type":"reference_video","url":"https://e.com/5.mp4"},{"type":"reference_video","url":"https://e.com/6.mp4"}]}}}`, code: "invalid_input_reference"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runChainWithModel(t, tc.raw, Seedance26FlashModel, "")
			require.NotNil(t, result.taskErr, "必须本地拒绝")
			assert.Equal(t, tc.code, result.taskErr.Code)
		})
	}
}
