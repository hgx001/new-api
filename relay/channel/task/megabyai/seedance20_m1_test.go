package megabyai

// ════════════════════════════════════════════════════════════════════════════
// seedance-2.0-fast-m1 / seedance-2.0-m1（2026-12-22 上架）
// ════════════════════════════════════════════════════════════════════════════
//
// 上游目录原文（两条一致，2026-12-22 /api/pricing 实查）：「9图3视频3音频，4-15秒，
// 不卡脸，按秒计费」（fast 另写「支持9:16和16:9」，标准版写「支持全比例」），
// 「带参考视频：按单价计费，计费时长 = 生成时长 + 全部参考视频的实际总时长。」
//
// 上游价目（按秒、分辨率档；带不带参考视频同价）：
//
//	seedance-2.0-fast-m1：480p ¥0.07/秒、720p ¥0.14/秒
//	seedance-2.0-m1     ：480p ¥0.09/秒、720p ¥0.19/秒
//
// 本站价 = 上游各档 + ¥0.04/秒（用户 2026-12-22 口径「上游 +4 分，同 m5」）：
//
//	fast：480p ¥0.11/秒、720p ¥0.18/秒（倍率 1.6364）
//	标准：480p ¥0.13/秒、720p ¥0.23/秒（倍率 1.7692）
//
// 本文件守四件会直接伤钱 / 伤客户预期的事：
//
//  1. **参考视频秒数必须并入计费秒数** —— 上游按「生成 + 参考」总秒数收钱，
//     只算生成秒数等于每单按秒白送成本（m5 是「参考视频不计费」，不能照抄）。
//  2. **计费必须同时给 seconds 与 size** —— 只给 size 就按 1 秒收钱；
//     只给 seconds 就抹掉 720p 的档位溢价。
//  3. **没有 1080p 档、时长 4–15 秒且必填** —— 上游价目只有 480p/720p；
//     按秒计费没有默认时长（猜一个就会错价）。
//  4. **素材上限 9/3/3** —— 与 T3（30/10/10）不同，沿用旧上限会放进上游必拒的请求。

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 能力表：两档分辨率、两档倍率、素材 9/3/3、时长 4–15。
func TestM1Capabilities(t *testing.T) {
	for _, modelName := range []string{Seedance20FastM1Model, Seedance20M1Model} {
		caps := capabilityFor(modelName)
		assert.Equal(t, []string{"480p", "720p"}, caps.Resolutions, "%s 只有两档分辨率", modelName)
		assert.InDelta(t, 1.0, caps.SizeRatios["480p"], 1e-9, "%s 的 480p 是基准档", modelName)
		assert.Equal(t, m1MaxReferenceImages, caps.MaxImages, modelName)
		assert.Equal(t, m1MaxReferenceVideos, caps.MaxVideos, modelName)
		assert.Equal(t, m1MaxReferenceAudios, caps.MaxAudios, modelName)
		assert.Equal(t, 4, caps.MinSeconds, modelName)
		assert.Equal(t, 15, caps.MaxSeconds, modelName)
		// 参考视频只并入秒数、不改单价：不该配 RefVideoSizeRatios。
		assert.Empty(t, caps.RefVideoSizeRatios, "%s 的参考视频不改单价", modelName)
	}

	// 两档不同价：720p 倍率必须各自对齐「上游价 +0.04」。
	assert.InDelta(t, 0.18/0.11, capabilityFor(Seedance20FastM1Model).SizeRatios["720p"], 1e-9,
		"fast: 720p ¥0.18 / 480p ¥0.11 = 1.6364")
	assert.InDelta(t, 0.23/0.13, capabilityFor(Seedance20M1Model).SizeRatios["720p"], 1e-9,
		"标准: 720p ¥0.23 / 480p ¥0.13 = 1.7692")
}

// 计费类别：统一契约 + 按秒 + 参考视频秒数并入；**不是**按次、不是「按次+分辨率档」。
func TestM1BillingCategories(t *testing.T) {
	for _, modelName := range []string{Seedance20FastM1Model, Seedance20M1Model} {
		require.True(t, megabyaiUnifiedContractModels[modelName],
			"%s 必须在统一契约集合，否则退化成 Sora 透传（参数不翻译）", modelName)
		require.True(t, megabyaiPerSecondModels[modelName], "%s 必须按秒计费", modelName)
		require.True(t, megabyaiRefVideoSecondsBilledModels[modelName],
			"%s 的参考视频秒数必须并入计费（上游计费时长 = 生成 + 参考）", modelName)
		require.False(t, megabyaiResolutionTierModels[modelName],
			"%s 是按秒档，进「按次+分辨率档」集合会被当成按次价", modelName)
		// 上游名与对外名一致：恒等映射（渠道漏配 model_mapping 也不会 404）。
		require.Equal(t, modelName, megabyaiUpstreamModels[modelName], modelName)
		require.True(t, usesUnifiedContract(&relaycommon.RelayInfo{OriginModelName: modelName}),
			"%s 必须被 usesUnifiedContract 认到", modelName)
	}
}

// 计费：按秒 + 分辨率档，两者必须同时出现。
func TestM1EstimateBillingHasSecondsAndSize(t *testing.T) {
	adaptor := &TaskAdaptor{}

	cases := []struct {
		modelName string
		seconds   int
		res       string
		wantSize  float64
	}{
		{Seedance20FastM1Model, 4, "480p", 1.0},
		{Seedance20FastM1Model, 4, "720p", 0.18 / 0.11},
		{Seedance20M1Model, 4, "480p", 1.0},
		{Seedance20M1Model, 15, "720p", 0.23 / 0.13},
	}
	for _, tc := range cases {
		info := &relaycommon.RelayInfo{OriginModelName: tc.modelName}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(wan30ResolutionContextKey, tc.res)
		c.Set(wan30DurationContextKey, tc.seconds)

		got := adaptor.EstimateBilling(c, info)
		require.Len(t, got, 2, "%s：按秒档必须同时给 seconds 与 size", tc.modelName)
		assert.Equal(t, float64(tc.seconds), got["seconds"],
			"%s：漏给 seconds 就会按 1 秒收费", tc.modelName)
		assert.InDelta(t, tc.wantSize, got["size"], 1e-9, tc.modelName)
	}
}

// 参考视频秒数并入：上游「计费时长 = 生成时长 + 参考视频总时长」，同单价 1:1。
//
// 例：生成 10 秒 + 参考视频合计 5 秒 → 按 15 秒收。少算参考秒数 = 每单白送成本。
func TestM1EstimateBillingAddsReferenceVideoSeconds(t *testing.T) {
	adaptor := &TaskAdaptor{}
	info := &relaycommon.RelayInfo{OriginModelName: Seedance20M1Model}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set(wan30ResolutionContextKey, "720p")
	c.Set(wan30DurationContextKey, 10)
	c.Set(wan30ReferenceVideoSecondsContextKey, 5)

	got := adaptor.EstimateBilling(c, info)
	require.Len(t, got, 2)
	assert.Equal(t, 15.0, got["seconds"], "参考视频 5 秒必须并入生成 10 秒")
	assert.InDelta(t, 0.23/0.13, got["size"], 1e-9)
}

// 没有参考视频时（context 里没有该键 / 为 0）秒数就是生成时长，不能凭空加。
func TestM1EstimateBillingWithoutReferenceVideo(t *testing.T) {
	adaptor := &TaskAdaptor{}
	info := &relaycommon.RelayInfo{OriginModelName: Seedance20FastM1Model}

	for _, refSeconds := range []int{0, -1} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(wan30ResolutionContextKey, "480p")
		c.Set(wan30DurationContextKey, 8)
		c.Set(wan30ReferenceVideoSecondsContextKey, refSeconds)

		got := adaptor.EstimateBilling(c, info)
		require.Len(t, got, 2)
		assert.Equal(t, 8.0, got["seconds"], "ref=%d 时不得凭空加秒数", refSeconds)
	}
}

// 反向保护：m5 两档**不得**读参考视频秒数键。
//
// m5 上游口径是「参考视频不计费」。若哪天把键读成通用行为，
// 这两档会立刻超收（客户为不参与计费的素材付钱），且日志看不出异常。
func TestM5IgnoresReferenceVideoSeconds(t *testing.T) {
	adaptor := &TaskAdaptor{}
	for _, modelName := range []string{Seedance20FastM5Model, Seedance20M5Model} {
		info := &relaycommon.RelayInfo{OriginModelName: modelName}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(wan30ResolutionContextKey, "480p")
		c.Set(wan30DurationContextKey, 6)
		c.Set(wan30ReferenceVideoSecondsContextKey, 9)

		got := adaptor.EstimateBilling(c, info)
		assert.Equal(t, 6.0, got["seconds"], "%s 的参考视频不计费，不得并入秒数", modelName)
	}
}

// 分辨率：480p/720p 通过，1080p 显式 400（上游根本没有这一档）。
func TestM1ResolutionWhitelist(t *testing.T) {
	for _, modelName := range []string{Seedance20FastM1Model, Seedance20M1Model} {
		caps := capabilityFor(modelName)
		for _, ok := range []string{"480p", "720p", "720P"} {
			_, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: ok}, caps)
			require.NoError(t, err, "%s 分辨率 %q 应通过", modelName, ok)
		}
		_, err := resolveMegabyaiResolution(relaycommon.TaskSubmitReq{Resolution: "1080p"}, caps)
		require.Error(t, err, "%s 没有 1080p 档，必须 400 而不是静默降到 720p", modelName)
		assert.Contains(t, err.Error(), "1080p")
	}
}

// 完整链路：客户端写法 → 上游提交体 + 计费倍率（不发任何上游请求）。
func TestM1ChainBillableRequest(t *testing.T) {
	result := runChainWithModel(t,
		`{"model":"seedance-2.0-fast-m1","prompt":"一只橘猫","duration":10,"resolution":"720p"}`,
		Seedance20FastM1Model, "")

	require.Nil(t, result.taskErr)
	assert.Equal(t, Seedance20FastM1Model, result.body["model"], "上游名与对外名一致")
	assert.Equal(t, "720p", result.body["resolution"])
	assert.InDelta(t, 10.0, result.body["duration"], 1e-9)
	require.Len(t, result.ratios, 2)
	assert.Equal(t, 10.0, result.ratios["seconds"])
	assert.InDelta(t, 0.18/0.11, result.ratios["size"], 1e-9)
}

// 按秒档缺时长必须 400：上游用默认值而我们按 1 秒收、或我们编一个默认值，都是静默错价。
func TestM1RequiresDuration(t *testing.T) {
	result := runChainWithModel(t,
		`{"model":"seedance-2.0-m1","prompt":"p","resolution":"480p"}`,
		Seedance20M1Model, "")

	require.NotNil(t, result.taskErr)
	assert.Equal(t, "invalid_duration", result.taskErr.Code)
}

// 越界时长同样 fail-loud（4–15 秒），不静默截断。
func TestM1RejectsOutOfRangeDuration(t *testing.T) {
	for _, duration := range []int{3, 16} {
		raw := fmt.Sprintf(`{"model":"seedance-2.0-m1","prompt":"p","resolution":"480p","duration":%d}`, duration)
		result := runChainWithModel(t, raw, Seedance20M1Model, "")
		require.NotNil(t, result.taskErr, "duration=%d 必须 400", duration)
		assert.Equal(t, "invalid_duration", result.taskErr.Code)
	}
}

// 参考视频探测失败必须 fail-loud：秒数参与计费，探测不到就等于付了钱没算钱。
// 这条同时钉住「m1 走的是计费级探测」，而不是 m5 那条「探测失败放行」的限长门控。
func TestM1ReferenceVideoProbeFailsLoud(t *testing.T) {
	result := runChainWithModel(t,
		`{"model":"seedance-2.0-m1","prompt":"p","resolution":"480p","duration":8,`+
			`"videos":["http://127.0.0.1:1/ref.mp4"]}`,
		Seedance20M1Model, "")

	require.NotNil(t, result.taskErr)
	assert.Equal(t, "invalid_input_reference", result.taskErr.Code)
	assert.Contains(t, result.taskErr.Message, "duration unavailable",
		"探测失败的口径必须是「拿不到时长，无法按秒计费」")
}

// 探测成功路径：参考视频真实秒数必须从 validate 一路走到计费。
//
// 用一个本地 httptest 提供的真实 MP4（只含 ftyp + mvhd，mvhd 声明 6 秒）代替真机素材：
// 不碰网络外网、不产生任何上游请求，但走的是生产同一条代码（下载 → ParseMP4Seconds →
// 写 context → EstimateBilling 并入 seconds）。
func TestM1ReferenceVideoSecondsProbedIntoBilling(t *testing.T) {
	// 生产默认开着 SSRF 防护（只许 80/443、不许私网），httptest 随机端口会被挡；
	// 这里按 wan3 的既有做法临时关掉，测完立即恢复（不污染其它用例）。
	fetchSetting := system_setting.GetFetchSetting()
	prevProtection, prevPrivate := fetchSetting.EnableSSRFProtection, fetchSetting.AllowPrivateIp
	fetchSetting.EnableSSRFProtection = false
	fetchSetting.AllowPrivateIp = true
	t.Cleanup(func() {
		fetchSetting.EnableSSRFProtection = prevProtection
		fetchSetting.AllowPrivateIp = prevPrivate
	})

	mp4 := buildTestMP4Seconds(6)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(mp4)
	}))
	defer server.Close()

	raw := `{"model":"seedance-2.0-fast-m1","prompt":"p","resolution":"720p","duration":4,` +
		`"videos":["` + server.URL + `/ref.mp4"]}`
	result := runChainWithModel(t, raw, Seedance20FastM1Model, "")

	require.Nil(t, result.taskErr)
	require.Len(t, result.ratios, 2)
	assert.Equal(t, 10.0, result.ratios["seconds"], "生成 4 秒 + 参考 6 秒 = 按 10 秒计费")
	assert.InDelta(t, 0.18/0.11, result.ratios["size"], 1e-9, "档位仍是 720p")

	videos, ok := result.body["referenceVideos"].([]any)
	require.True(t, ok, "参考视频必须原样下发给上游（条数进上游按秒计费口径）")
	require.Len(t, videos, 1)
}

// buildTestMP4Seconds 造一个最小可解析 MP4（ftyp + moov/mvhd，声明固定秒数）。
//
// 只服务本文件：taskcommon 的同名测试辅助是包内私有，跨包拿不到；
// 真机素材不可用（且不允许真实生成测试），本地 httptest 是唯一不涉及外网的验法。
func buildTestMP4Seconds(seconds float64) []byte {
	box := func(boxType string, payload []byte) []byte {
		size := uint32(8 + len(payload))
		out := []byte{byte(size >> 24), byte(size >> 16), byte(size >> 8), byte(size)}
		out = append(out, boxType...)
		return append(out, payload...)
	}

	duration := uint32(seconds)
	mvhd := []byte{
		0, 0, 0, 0, // version 0 + flags
		0, 0, 0, 0, // creation time
		0, 0, 0, 0, // modification time
		0, 0, 0, 1, // timescale = 1（1 tick/秒，duration 就是秒数）
		byte(duration >> 24), byte(duration >> 16), byte(duration >> 8), byte(duration),
	}
	// rate(4) + volume(2) + reserved(10) + matrix(36) + predefined(24) + next_track(4)
	mvhd = append(mvhd, make([]byte, 76)...)

	ftyp := box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2"))
	return append(ftyp, box("moov", box("mvhd", mvhd))...)
}

// 同一批素材在 m5 上走的是「限长门控」：探测失败放行，不拒绝请求。
// 两边口径必须不同 —— 一个是计费依赖，一个只是限长。
func TestM5ReferenceVideoUnmeasurableStillPasses(t *testing.T) {
	result := runChainWithModel(t,
		`{"model":"seedance-2.0-m5","prompt":"p","resolution":"480p","duration":8,`+
			`"videos":["http://127.0.0.1:1/ref.mp4"]}`,
		Seedance20M5Model, "")

	require.Nil(t, result.taskErr, "m5 的参考视频不参与计费，探测失败应放行")
	require.Len(t, result.ratios, 2)
	assert.Equal(t, 8.0, result.ratios["seconds"])
}

// 兜底价：广场徽标读 defaultModelPrice 的 480p 秒价，720p 由倍率乘上去。
// 两处必须成对改 —— 只改一边就会「徽标 ¥0.11 实际收 ¥0.18」。
func TestM1DefaultPrices(t *testing.T) {
	prices := ratio_setting.GetDefaultModelPriceMap()

	fastPrice, ok := prices[Seedance20FastM1Model]
	require.True(t, ok, "defaultModelPrice 必须有 seedance-2.0-fast-m1 的兜底价")
	assert.InDelta(t, 0.11/7.3, fastPrice, 1e-9, "兜底价应为 480p ¥0.11/秒（USD2RMB 7.3 换算）")

	stdPrice, ok := prices[Seedance20M1Model]
	require.True(t, ok, "defaultModelPrice 必须有 seedance-2.0-m1 的兜底价")
	assert.InDelta(t, 0.13/7.3, stdPrice, 1e-9, "兜底价应为 480p ¥0.13/秒（USD2RMB 7.3 换算）")

	// 基准价 × 倍率 = 720p 秒价（改价必须两边一起改）。
	assert.InDelta(t, 0.18/7.3, fastPrice*capabilityFor(Seedance20FastM1Model).SizeRatios["720p"], 1e-9)
	assert.InDelta(t, 0.23/7.3, stdPrice*capabilityFor(Seedance20M1Model).SizeRatios["720p"], 1e-9)
}
