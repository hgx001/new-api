package megabyai

// ════════════════════════════════════════════════════════════════════════════
// seedance-2.6-m3（对外名）→ 上游 seedance-2.6-flash-m3（2026-12-19 接入 MegaAI）
// ════════════════════════════════════════════════════════════════════════════
//
// 上游目录原文（/api/pricing）：720p / 1080p、4–30 秒、最多 10 图 / 5 视频 / 5 音频，
// **按输出秒数计费**；且**参考视频会改变单价**：
//
//	720p  无参考视频 ¥0.10/秒、带参考视频 ¥0.19/秒
//	1080p 无参考视频 ¥0.40/秒、带参考视频 ¥0.78/秒
//
// 用户 2026-12-19 口径：对外名去掉 flash（`seedance-2.6-m3`），售价各档 **+¥0.10/秒**：
//
//	720p  0.20 / 0.29
//	1080p 0.50 / 0.88（元/秒）
//
// 基准价（720p 无参考）落在 defaultModelPrice；其余三档由这里的倍率乘上去
// （目标价 ÷ 0.20 = 1.0 / 1.45 / 2.5 / 4.4）。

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
			wantSize:   1.45,
			wantSecond: 10,
		},
		{
			name:       "1080p 无参考视频",
			raw:        `{"model":"seedance-2.6-m3","prompt":"p","resolution":"1080p","duration":30}`,
			wantSize:   2.5,
			wantSecond: 30,
		},
		{
			name: "1080p 带参考视频",
			raw: `{"model":"seedance-2.6-m3","prompt":"p","resolution":"1080p","duration":30,` +
				`"media":[{"type":"reference_video","url":"https://e.com/v.mp4"}]}`,
			wantSize:   4.4,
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
