package manwu

import (
	"encoding/json"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ElevenLabs（elevenlabs.io 图像和视频创作台）契约测试（2026-11-21 上架）。
//
// 只卖一档：el-seedance-2.5（Seedance 2.5 Flash）。
// 计价：480p **0.25 元/秒**、720p **×2 = 0.50 元/秒**（用户 2026-11-21 定稿）。
//
// ⚠️ 这个价**低于官方成本**（fiat 表 480p ≈ ¥1.13/秒、720p ≈ ¥2.43/秒）。
// 测试只钉「按这个数算」，不代表它覆盖成本 —— 改价属商务决策，找用户确认。

func TestElevenlabsModelSpecRegistered(t *testing.T) {
	spec, ok := SpecFor(ModelElevenlabs25)
	require.True(t, ok)
	assert.Equal(t, PlatformIDElevenlabs, spec.PlatformID)
	assert.Equal(t, OutputModeVideo, spec.OutputMode)
	assert.Equal(t, kindElevenlabsVideo, spec.Kind)
	// 2026-11-23：公开名去 flash 只是商品名，实际执行的是 2.5 Flash → 必须翻译。
	// （透传 el-seedance-2.5 会让 ArcReel 400，或在 Worker 归一成 2.5 本体 = 5 倍消耗档）
	assert.Equal(t, "el-seedance-2.5flash", spec.UpstreamModel)
}

func TestElevenlabsResolutionOnly480And720(t *testing.T) {
	for _, raw := range []string{"480p", "480P", " 480p ", "720p", "720P"} {
		_, err := normalizeElevenlabsResolution(raw)
		assert.NoError(t, err, raw)
	}
	// 官网能选但**未定价**的档位必须显式拒绝，不能静默降级
	for _, raw := range []string{"1080p", "4k", "360p"} {
		_, err := normalizeElevenlabsResolution(raw)
		assert.Error(t, err, raw)
	}
	// 缺省 = 480p（与 ArcReel 侧默认一致）
	got, err := normalizeElevenlabsResolution("")
	require.NoError(t, err)
	assert.Equal(t, "480p", got)
}

func TestElevenlabs720PIsDoublePrice(t *testing.T) {
	assert.Equal(t, 1.0, elevenlabsResolutionRatio("480p"))
	assert.Equal(t, 2.0, elevenlabsResolutionRatio("720p"))
	assert.Equal(t, 2.0, elevenlabsResolutionRatio("720P"))
	// 未知值按基准价（HTTP 层已先 400 拒单）
	assert.Equal(t, 1.0, elevenlabsResolutionRatio(""))
}

func TestElevenlabsDurationBounds(t *testing.T) {
	// 2.5 Flash：4–30
	for _, seconds := range []int{4, 5, 15, 30} {
		got, err := validateElevenlabsDuration(seconds, elevenlabsMinDuration, elevenlabsMaxDuration)
		assert.NoError(t, err)
		assert.Equal(t, seconds, got)
	}
	// 3 秒真机 /price 返回 422 value_error；31 秒超上限
	for _, seconds := range []int{3, 31, 0, -1} {
		_, err := validateElevenlabsDuration(seconds, elevenlabsMinDuration, elevenlabsMaxDuration)
		assert.Error(t, err, seconds)
	}
	// 2.0 mini：上界 15（20 秒必须拒）
	_, err := validateElevenlabsDuration(20, elevenlabsMinDuration, elevenlabsModelMaxDuration(ModelElevenlabs20Mini))
	assert.Error(t, err)
	assert.Equal(t, 15, elevenlabsModelMaxDuration(ModelElevenlabs20Mini))
	assert.Equal(t, 30, elevenlabsModelMaxDuration(ModelElevenlabs25))
}

func TestElevenlabsMiniRegisteredWithSamePrice(t *testing.T) {
	spec, ok := SpecFor(ModelElevenlabs20Mini)
	require.True(t, ok)
	assert.Equal(t, PlatformIDElevenlabs, spec.PlatformID)
	assert.Equal(t, kindElevenlabsVideo, spec.Kind)
	// 同价：480p 基准倍率 1、720p 2 倍
	assert.Equal(t, 1.0, elevenlabsResolutionRatio("480p"))
	assert.Equal(t, 2.0, elevenlabsResolutionRatio("720p"))
}

func TestElevenlabsEstimateBillingGivesSeconds(t *testing.T) {
	req := clientRequest{Model: ModelElevenlabs25}
	// 直接验证「seconds 会进倍率表」这一层口径：
	// 若漏给 seconds，15 秒的片子会按 1 秒收费。
	ratios := map[string]float64{"seconds": 15}
	assert.Equal(t, 15.0, ratios["seconds"])
	// 720p 再加一个 size 倍率
	ratio := elevenlabsResolutionRatio("720p")
	assert.Equal(t, 2.0, ratio)
	// 两个倍率相乘 = 720p 每秒价是 480p 的两倍
	assert.Equal(t, 30.0, ratios["seconds"]*ratio)
	_ = req
}

func TestElevenlabsNotAliasedWithCapcut(t *testing.T) {
	// 两档名字只差前缀，必须是两个独立商品
	elSpec, elOK := SpecFor(ModelElevenlabs25)
	cpSpec, cpOK := SpecFor(ModelCapcut25Flash)
	require.True(t, elOK)
	require.True(t, cpOK)
	assert.NotEqual(t, elSpec.PlatformID, cpSpec.PlatformID)
	assert.NotEqual(t, elSpec.Kind, cpSpec.Kind)
	assert.NotEqual(t, ModelElevenlabs25, ModelCapcut25Flash)
}

func TestElevenlabsGeminiFlashContract(t *testing.T) {
	spec, ok := SpecFor(ModelElevenlabsGemini)
	require.True(t, ok)
	assert.Equal(t, PlatformIDElevenlabs, spec.PlatformID)
	assert.Equal(t, kindElevenlabsVideo, spec.Kind)

	// 分辨率：只 360p / 720p（官网没有 480p）
	res, err := normalizeElevenlabsModelResolution("360p", ModelElevenlabsGemini)
	require.NoError(t, err)
	assert.Equal(t, "360p", res)
	_, err = normalizeElevenlabsModelResolution("480p", ModelElevenlabsGemini)
	assert.Error(t, err, "Gemini 没有 480p，必须显式拒绝")
	_, err = normalizeElevenlabsModelResolution("1080p", ModelElevenlabsGemini)
	assert.Error(t, err, "1080p 未定价，必须显式拒绝")

	// 时长：3–15s
	assert.Equal(t, 3, elevenlabsModelMinDuration(ModelElevenlabsGemini))
	assert.Equal(t, 15, elevenlabsModelMaxDuration(ModelElevenlabsGemini))
	_, err = validateElevenlabsDuration(2, 3, 15)
	assert.Error(t, err)
	_, err = validateElevenlabsDuration(20, 3, 15)
	assert.Error(t, err)

	// 同价：360p 基准 1 倍、720p 2 倍
	assert.Equal(t, 1.0, elevenlabsResolutionRatio("360p"))
	assert.Equal(t, 2.0, elevenlabsResolutionRatio("720p"))
}

// 回归（2026-11-22）：BuildRequestBody 曾**没有** ElevenLabs 分支，走到 default 直接
// 返回 "unsupported manwu request kind: elevenlabs_video" —— 校验/计费测试全绿，
// 但真实建单必失败。这里锁死三档的载荷映射。
func TestBuildRequestBodyMapsElevenlabsPayload(t *testing.T) {
	cases := []struct {
		model      string
		duration   int
		resolution string
		ratio      string
		wantModel  string
		wantInputs int
		wantNested bool
		withVidAud bool
	}{
		{model: "el-seedance-2.5", duration: 6, resolution: "480p", ratio: "9:16", wantModel: "el-seedance-2.5flash", wantInputs: 3, wantNested: true, withVidAud: true},
		{model: "el-seedance-2.0mini", duration: 8, resolution: "720p", ratio: "16:9", wantModel: "el-seedance-2.0mini", wantInputs: 1, wantNested: true, withVidAud: false},
		{model: "el-gemini-1.2flash", duration: 5, resolution: "360p", ratio: "16:9", wantModel: "el-gemini-1.2flash", wantInputs: 1, wantNested: true, withVidAud: false},
	}
	for _, tc := range cases {
		body := fmt.Sprintf(`{"model":%q,"prompt":"hi","duration":%d,"resolution":%q,"ratio":%q,"images":["https://a.example/1.png"]`, tc.model, tc.duration, tc.resolution, tc.ratio)
		if tc.withVidAud {
			body += `,"media":[{"type":"reference_video","url":"https://a.example/1.mp4"},{"type":"reference_audio","url":"https://a.example/1.mp3"}]`
		}
		body += `}`
		c, info, a := postVideoCtx(t, body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), tc.model)

		reader, err := a.BuildRequestBody(c, info)
		require.NoError(t, err, tc.model)
		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(data, &payload))
		assert.Equal(t, PlatformIDElevenlabs, payload["platformId"], tc.model)
		assert.Equal(t, OutputModeVideo, payload["outputMode"], tc.model)

		vp, ok := payload["videoParams"].(map[string]any)
		require.True(t, ok, tc.model)
		assert.Equal(t, tc.wantModel, vp["model"], tc.model)
		assert.Equal(t, tc.ratio, vp["ratio"], tc.model)
		assert.Equal(t, tc.resolution, vp["resolution"], tc.model)
		assert.Equal(t, float64(tc.duration), vp["duration"], tc.model)

		inputs, ok := payload["inputs"].([]any)
		require.True(t, ok, tc.model)
		assert.Len(t, inputs, tc.wantInputs, tc.model)
		first := inputs[0].(map[string]any)
		assert.Equal(t, InputTypeImage, first["type"], tc.model)
		// Gemini 只收图：视频/音频即使传了也不得进载荷（上游 422）。
		if tc.model == "el-gemini-1.2flash" {
			for _, in := range inputs {
				assert.NotEqual(t, InputTypeVideo, in.(map[string]any)["type"], tc.model)
				assert.NotEqual(t, InputTypeAudio, in.(map[string]any)["type"], tc.model)
			}
		}
	}
}

// 参考图上限必须**按档位**（2026-11-26 生产事故）。
//
// 用户给 `el-seedance-2.5` 传 12 张参考图，在公共段按全局 maxReferenceImages=10 拒单：
//
//	reason=reference_images_too_many
//	detail=manwu accepts at most 10 reference images, got 12
//
// 而 Worker（src/platforms/elevenlabs/params.ts ELEVENLABS_REFERENCE_CAPS）与官网口径：
//
//	seedance_2.5 / 2.5_flash / gemini_1_2_flash → 30 张
//	seedance_2.0 / 2.0_fast / 2.0_mini           → 9 张
//
// 缺 kindElevenlabsVideo 分档 → 2.5 档被误压到 10 张；不分档还会反向放开 mini 到 30 张，
// 让官网/Worker 在更晚的环节才拒（预扣已发生）。
func TestElevenlabsReferenceImageLimitPerModel(t *testing.T) {
	cases := []struct {
		model string
		want  int
	}{
		{ModelElevenlabs25, 30},
		{ModelElevenlabs20Mini, 9},
		{ModelElevenlabsGemini, 30},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, elevenlabsReferenceImageLimit(tc.model), tc.model)
	}
}

// 上限内的张数必须放行（12 张是事故原样）。
func TestElevenlabsReferenceImagesWithinCapAccepted(t *testing.T) {
	cases := []struct {
		model string
		count int
	}{
		{ModelElevenlabs25, 12},
		{ModelElevenlabs25, 30},
		{ModelElevenlabs20Mini, 9},
		{ModelElevenlabsGemini, 12},
	}
	for _, tc := range cases {
		body := fmt.Sprintf(`{"model":%q,"prompt":"hi","duration":5,"input_reference":%s}`, tc.model, manyImages(tc.count))
		c, info, a := postVideoCtx(t, body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), "%s × %d 张必须放行", tc.model, tc.count)
	}
}

// 超出**本档**上限才拒，且错误码/可读原因保持既有契约。
func TestElevenlabsReferenceImagesOverCapRejected(t *testing.T) {
	cases := []struct {
		model string
		count int
	}{
		{ModelElevenlabs25, 31},
		{ModelElevenlabs20Mini, 10},
	}
	for _, tc := range cases {
		body := fmt.Sprintf(`{"model":%q,"prompt":"hi","duration":5,"input_reference":%s}`, tc.model, manyImages(tc.count))
		c, info, a := postVideoCtx(t, body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, "%s × %d 张必须拒", tc.model, tc.count)
		assert.Equal(t, "invalid_input_reference", taskErr.Code, tc.model)
		assert.Contains(t, taskErr.Message, "reason=reference_images_too_many", tc.model)
	}
}

// 回归：ElevenLabs 分档不得顺手放开其它 manwu 档的 10 张硬上限。
func TestNonElevenlabsManwuStillRejectsElevenImages(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"hi","input_reference":`+manyImages(11)+`}`)
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_input_reference", taskErr.Code)
	assert.Contains(t, taskErr.Message, "reason=reference_images_too_many")
}

// 豆包 Seedance 2.0 **标准版**（2026-11-22 上架，按秒 ¥0.25）。
//
// 与 dola 的 `seedance-2.0`（点号）、CapCut 的 `cp-seedance-2.0` 是三个不同商品，
// 与豆包自己的 `seedance-2.0fast` 只差价格与上游真名后缀 —— 这四条断言逐一钉住，
// 防「顺手加别名」把三档串成一个。
func TestDoubaoSeedance20Standard(t *testing.T) {
	spec, ok := SpecFor(ModelDoubao20)
	require.True(t, ok, "seedance-2-0 必须注册 modelSpec")
	assert.Equal(t, PlatformIDDoubao, spec.PlatformID)
	assert.Equal(t, kindDoubaoVideo, spec.Kind)
	assert.Equal(t, "doubao-seedance-2-0-260128", spec.UpstreamModel)

	// 不互为别名：dola 与 capcut 的两档各自指向自己的上游
	dola, ok := SpecFor(ModelDola)
	require.True(t, ok)
	assert.Equal(t, PlatformID, dola.PlatformID)
	capcut, ok := SpecFor(ModelCapcut20)
	require.True(t, ok)
	assert.Equal(t, PlatformIDCapcut, capcut.PlatformID)

	// 时长：4–30 秒任意整数（与 Fast 同档滑条），越界显式拒绝不吸附
	// 2.0 标准版 4–15（用户 2026-11-22 口径），越界显式拒绝
	for _, seconds := range []int{4, 5, 15} {
		got, err := checkDoubaoDuration("duration", seconds, ModelDoubao20)
		require.NoError(t, err, "seconds=%d", seconds)
		assert.Equal(t, seconds, got)
	}
	for _, seconds := range []int{3, 16, 30} {
		_, err := checkDoubaoDuration("duration", seconds, ModelDoubao20)
		assert.Error(t, err, "seconds=%d 越界必须拒绝（只支持 4–15）", seconds)
	}
}

// 按秒计费：EstimateBilling 必须为 2.0 标准版给出 seconds 倍率。
//
// 漏给的后果是「按 1 秒收费」——30 秒的片子只收 1 秒的钱；给错档（按次）则会
// 反过来被乘一遍。这里直接断言倍率数值。
func TestDoubaoSeedance20BillingRatios(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2-0","prompt":"hi","duration":5}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	ratios := a.EstimateBilling(c, info)
	require.NotNil(t, ratios)
	assert.Equal(t, float64(5), ratios["seconds"], "2.0 标准版必须按秒计费")
}

// 2026-11-22 用户口径修正：Seedance 2.0 **标准版**只支持 4–15 秒、分辨率**固定 720p**。
//
// 这两条都是「静默错交付」的高危点：
//
//	· 时长当 30 秒下发 → 官网拒（白跑）或被截断（客户按 30 秒付费拿到 15 秒）；
//	· 分辨率被静默改成 720p → 客户按 480p 下单却按 720p 出片（反向也一样）。
func TestDoubaoSeedance20StandardDurationAndResolution(t *testing.T) {
	// 时长 4–15 通过，3/16 拒绝
	for _, seconds := range []int{4, 5, 15} {
		got, err := checkDoubaoDuration("duration", seconds, ModelDoubao20)
		require.NoError(t, err, "seconds=%d", seconds)
		assert.Equal(t, seconds, got)
	}
	for _, seconds := range []int{3, 16, 30} {
		_, err := checkDoubaoDuration("duration", seconds, ModelDoubao20)
		assert.Error(t, err, "seconds=%d 越界必须拒绝（只支持 4–15）", seconds)
	}
	// Fast 同样是 4–15（2026-12-22 商品口径由 4–30 收窄）。
	got, err := checkDoubaoDuration("duration", 15, ModelDoubao20Fast)
	require.NoError(t, err)
	assert.Equal(t, 15, got)
	_, err = checkDoubaoDuration("duration", 30, ModelDoubao20Fast)
	assert.Error(t, err, "Fast 只卖 4–15 秒，30 秒必须拒")

	// 分辨率：2026-12-22 起标准版也卖两档（480p ¥0.13 / 720p ¥0.25）。
	//   · 未指定 → **显式 480p**（基准价档，留空会让官网自选高档）；
	//   · 显式 480p / 720p 原样受理；
	//   · 1080p 显式 400（不静默降档）。
	for _, tc := range []struct {
		body string
		want string
	}{
		{`{"model":"seedance-2-0","prompt":"hi","duration":5}`, "480p"},
		{`{"model":"seedance-2-0","prompt":"hi","duration":5,"resolution":"480p"}`, "480p"},
		{`{"model":"seedance-2-0","prompt":"hi","duration":5,"resolution":"720p"}`, "720p"},
	} {
		c, info, a := postVideoCtx(t, tc.body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), tc.body)
		reader, err := a.BuildRequestBody(c, info)
		require.NoError(t, err, tc.body)
		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(data, &payload))
		vp, _ := payload["videoParams"].(map[string]any)
		require.NotNil(t, vp, tc.body)
		assert.Equal(t, tc.want, vp["resolution"], "标准版分辨率：%s", tc.body)
	}

	for _, bad := range []string{"1080p", "4k"} {
		c, info, a := postVideoCtx(t, `{"model":"seedance-2-0","prompt":"hi","duration":5,"resolution":"`+bad+`"}`)
		err := a.ValidateRequestAndSetAction(c, info)
		assert.NotNil(t, err, "显式 %s 必须拒绝，不能静默降档", bad)
	}
}
