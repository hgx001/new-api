package youzanwan3

// ════════════════════════════════════════════════════════════════════════════
// sd2.5-yg（Seedance 2.5 · 内卷专供，2026-12-12 上架）
// ════════════════════════════════════════════════════════════════════════════
//
// 上游契约（api.youzan666.vip/docs 的 sd2.5-yg 专节 + /api/pricing 2026-12-12 实查）：
//   - 分辨率 480p / 720p 两档；
//   - 时长 4–30 整数秒，文档示例缺省 5 秒；
//   - 画幅 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9，缺省 16:9；
//   - 素材：图片/视频/音频参考合计 ≤50 项；首尾帧各一张，与普通参考互斥；
//   - 参数形态 seconds + 小写 resolution + ratio + media。
//
// 计费（本组测试最要紧的一条）：上游 billing_expr 四个 tier 全部 per_call 3.0
// （480p/720p × 有无参考视频同价）= 上游成本 ¥3.0/条；对外 **¥4.5/条**。
// 所以 EstimateBilling 必须返回 nil，且模型必须登记进 constant.TaskPerCallModels
// —— 前者漏了会把 ¥4.5 乘成 ¥4.5 × 30 = ¥135，后者漏了路由层补秒数时照乘。

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/require"
)

func sd25YgReq(seconds int, resolution, ratio string) relaycommon.TaskSubmitReq {
	req := relaycommon.TaskSubmitReq{
		Model:  sd25YgModel,
		Prompt: "海边木栈道缓慢推进",
	}
	if seconds > 0 {
		req.Duration = seconds
	}
	if resolution != "" {
		req.Resolution = resolution
	}
	if ratio != "" {
		req.Ratio = ratio
	}
	return req
}

// 公开名 == 上游 ID，恒等映射（上游 /v1/models 里就叫 sd2.5-yg）。
func TestSd25YgUpstreamModelIsIdentity(t *testing.T) {
	got, err := upstreamModelFor(sd25YgModel)
	require.NoError(t, err)
	require.Equal(t, "sd2.5-yg", got)
}

// 它不是促销族成员，也不该被当成任何别名去改派 —— 直连就是 sd2.5-yg。
func TestSd25YgIsNotPromoFamilyMember(t *testing.T) {
	require.False(t, constant.IsSeedance25Family(sd25YgModel),
		"sd2.5-yg 是上游独立商品，不是 seedance2.5 促销族成员")
	got, err := upstreamModelForRequest(sd25YgReq(5, "720P", ""))
	require.NoError(t, err)
	require.Equal(t, "sd2.5-yg", got, "sd2.5-yg 不得被改派到任何促销族/常驻目标")
}

// ⚠️ sd2.5-yg **必须不** 在 TaskPerCallModels 里：2026-12-13 起两档不同价
// （480P ¥4.50 / 720P ¥5.00），靠 size 倍率表达 720P 溢价。名单会在
// mergeEstimatedRatios / applyBillingRatios / resolveSubmitQuota 三处
// 清空全部倍率 → 720P 只收 ¥4.50，每单少收 ¥0.50。
func TestSd25YgNotInPerCallList(t *testing.T) {
	require.False(t, constant.IsTaskPerCallModel(sd25YgModel),
		"sd2.5-yg 两档不同价，登进按次名单会清空 size 倍率，少收 720P 的溢价")
	require.False(t, constant.IsSeedance25Family(sd25YgModel))
}

// EstimateBilling 必须返 **{"size": ratio}**，且**绝不能带 seconds**：
// 带了就把 ¥4.5 乘成 ¥4.5 × 30 = ¥135。
// 走真入口（gin context + RelayInfo）断言。
func TestSd25YgEstimateBillingSizeOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		resolution string
		want       float64
	}{
		{"", 5.0 / 4.5},     // 不传 → 缺省 720P
		{"480P", 1.0},       // 最低价档
		{"720P", 5.0 / 4.5}, // 溢价档
	}
	for _, tc := range cases {
		for _, seconds := range []int{4, 5, 15, 30} {
			context, _ := gin.CreateTestContext(httptest.NewRecorder())
			context.Set("task_request", sd25YgReq(seconds, tc.resolution, ""))
			info := &relaycommon.RelayInfo{OriginModelName: sd25YgModel}
			got := (&TaskAdaptor{}).EstimateBilling(context, info)
			require.Equal(t, map[string]float64{"size": tc.want}, got,
				"resolution=%q seconds=%d", tc.resolution, seconds)
			require.NotContains(t, got, "seconds",
				"按条计价绝不能带 seconds（¥4.5 × 30 = ¥135）")
		}
	}
}

// 分辨率：480P / 720P 两档都放行（同价，不存在静默改档问题）。
func TestSd25YgResolutionNormalization(t *testing.T) {
	cases := map[string]string{
		"480P": "480P",
		"480p": "480P",
		"480":  "480P",
		"720P": "720P",
		"720p": "720P",
		"720":  "720P",
	}
	for input, want := range cases {
		require.Equal(t, want, normalizeResolutionForModel(sd25YgModel, normalizeResolution(input)),
			"输入 %q 应归一为 %s", input, want)
	}
	// 1080P 上游没有这一档：归一出空串，由校验阶段 400。
	require.Equal(t, "", normalizeResolutionForModel(sd25YgModel, "1080P"))
	// 缺省档是 720P（文档示例值；同价时不替客户降质）。
	require.Equal(t, "720P", defaultResolutionForModel(sd25YgModel))
}

// 1080P 显式请求必须 400：上游没有这一档，归一落空串后会被静默降到 720P。
func TestSd25YgExplicitUnsupportedResolutionRejected(t *testing.T) {
	for _, resolution := range []string{"1080P", "1080p", "2160P", "4K", "2K"} {
		taskErr := validateSd25YgExplicitResolution(sd25YgReq(5, resolution, ""))
		require.NotNil(t, taskErr, "%s 应被拒", resolution)
		require.Equal(t, 400, taskErr.StatusCode)
	}
	// 两档在售档位放行，空值也放行（走缺省 720P）。
	for _, resolution := range []string{"480P", "720P", "480p", "720p", ""} {
		require.Nil(t, validateSd25YgExplicitResolution(sd25YgReq(5, resolution, "")),
			"%q 应放行", resolution)
	}
	// metadata 里的 resolution 同样要卡。
	req := sd25YgReq(5, "", "")
	req.Metadata = map[string]interface{}{"resolution": "1080p"}
	require.NotNil(t, validateSd25YgExplicitResolution(req), "metadata 里的 1080p 也必须拒")
	// 其它模型不受本校验影响（此处 model 不是 sd2.5-yg，必须放行）。
	reqOther := sd25YgReq(5, "1080P", "")
	reqOther.Model = hkWan3Model
	require.Nil(t, validateSd25YgExplicitResolution(reqOther), "别的模型不应被本条校验误伤")
}

// 客户只给 size 不给 resolution 时按短边推档位，不静默落 720P。
func TestSd25YgResolutionFromSize(t *testing.T) {
	cases := map[string]string{
		"854x480":   "480P",
		"480x854":   "480P",
		"640x480":   "480P",
		"1280x720":  "720P",
		"720x1280":  "720P",
		"1920x1080": "", // 上游没有 1080P 档，交给校验阶段 400
		"1080x1920": "",
		"1080x1080": "",
		"":          "",
		"720p":      "",
	}
	for input, want := range cases {
		require.Equal(t, want, sd25YgResolutionFromSize(input), "size %q", input)
	}
	// resolution 优先于 size（客户两个都传时以显式档位为准）。
	req := sd25YgReq(5, "480P", "")
	req.Size = "1920x1080"
	require.Equal(t, "480P", resolveResolutionForModel(req, sd25YgModel))
}

// 时长：4–30 整秒；缺省 5 秒；越界在 validate 阶段 400（不夹紧）。
func TestSd25YgDurationBounds(t *testing.T) {
	require.Equal(t, 5, resolveDurationForModel(sd25YgReq(0, "", ""), sd25YgModel),
		"不传时长应取文档示例 5 秒")
	for _, seconds := range []int{4, 10, 30} {
		require.Equal(t, seconds, resolveDurationForModel(sd25YgReq(seconds, "", ""), sd25YgModel))
	}
	// 越界兜底夹紧（路由层改写进来的秒数走这条）。
	require.Equal(t, 4, resolveDurationForModel(sd25YgReq(2, "", ""), sd25YgModel))
	require.Equal(t, 30, resolveDurationForModel(sd25YgReq(45, "", ""), sd25YgModel))
}

// 显式越界必须 400：3 秒（低于下界）与 31 秒（高于上界）；边界值放行。
func TestSd25YgExplicitDurationOutOfRangeRejected(t *testing.T) {
	for _, seconds := range []int{3, 31} {
		taskErr := validateExplicitDurationForModel(sd25YgReq(seconds, "720P", ""))
		require.NotNil(t, taskErr, "%d 秒应被拒", seconds)
		require.Equal(t, 400, taskErr.StatusCode)
	}
	for _, seconds := range []int{4, 30} {
		require.Nil(t, validateExplicitDurationForModel(sd25YgReq(seconds, "720P", "")))
	}
}

// 画幅白名单：六档全放行（**有** 21:9、**无** adaptive/auto），其他写法落 16:9。
func TestSd25YgRatioWhitelist(t *testing.T) {
	for _, ratio := range []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"} {
		req := sd25YgReq(5, "720P", ratio)
		require.Equal(t, ratio, resolveRatio(req), "画幅 %s 应原样下发", ratio)
	}
	for _, ratio := range []string{"adaptive", "auto", "3:2", ""} {
		req := sd25YgReq(5, "720P", ratio)
		require.Equal(t, "16:9", resolveRatio(req), "画幅 %q 应落缺省 16:9", ratio)
	}
}

// 请求体形态：seconds（整数）+ 小写 resolution + ratio + media；不传 audio。
func TestSd25YgRequestBodyForm(t *testing.T) {
	req := sd25YgReq(10, "480P", "9:16")
	req.Media = []relaycommon.TaskMedia{
		{Type: "reference_image", URL: "https://example.com/a.jpg"},
	}
	raw, err := buildSd25YgRequestBody(req, "sd2.5-yg", "test prompt", req.Media)
	require.NoError(t, err)
	body := decodeBody(t, raw)

	require.Equal(t, "sd2.5-yg", body["model"])
	require.Equal(t, "test prompt", body["prompt"])
	require.EqualValues(t, 10, body["seconds"])
	require.Equal(t, "480p", body["resolution"], "分辨率必须下发小写")
	require.Equal(t, "9:16", body["ratio"])
	require.NotNil(t, body["media"])
	// 不替客户决定音轨（上游文档未声明该字段默认值）。
	_, hasAudio := body["audio"]
	require.False(t, hasAudio, "sd2.5-yg 不应无条件下发 audio")
	// 时长字段只发 seconds，不双发 duration。
	_, hasDuration := body["duration"]
	require.False(t, hasDuration, "sd2.5-yg 只发 seconds")
}

// 素材：参考视频 / 参考音频放行（上游该模型支持三类参考）。
func TestSd25YgAllowsReferenceVideoAndAudio(t *testing.T) {
	media := []relaycommon.TaskMedia{
		{Type: "reference_image", URL: "https://example.com/a.jpg"},
		{Type: "reference_video", URL: "https://example.com/b.mp4"},
		{Type: "reference_audio", URL: "https://example.com/c.mp3"},
	}
	require.NoError(t, validateMedia(media, sd25YgModel),
		"sd2.5-yg 支持参考视频/音频，本地不得套 wan3.0-video 的「仅参考图」闸门")
}

// 首尾帧：上游支持（各一张、尾帧需首帧、与普通参考互斥）。
func TestSd25YgFrameMedia(t *testing.T) {
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{
		{Type: "first_frame", URL: "https://example.com/f.jpg"},
	}, sd25YgModel), "纯首帧应放行")

	require.NoError(t, validateMedia([]relaycommon.TaskMedia{
		{Type: "first_frame", URL: "https://example.com/f.jpg"},
		{Type: "last_frame", URL: "https://example.com/l.jpg"},
	}, sd25YgModel), "首帧 + 尾帧应放行")

	require.Error(t, validateMedia([]relaycommon.TaskMedia{
		{Type: "last_frame", URL: "https://example.com/l.jpg"},
	}, sd25YgModel), "尾帧缺首帧必须本地拒（上游必拒）")

	require.Error(t, validateMedia([]relaycommon.TaskMedia{
		{Type: "first_frame", URL: "https://example.com/f.jpg"},
		{Type: "reference_image", URL: "https://example.com/a.jpg"},
	}, sd25YgModel), "首尾帧与普通参考素材混用必须本地拒（上游必拒）")

	require.Error(t, validateMedia([]relaycommon.TaskMedia{
		{Type: "first_frame", URL: "https://example.com/f1.jpg"},
		{Type: "first_frame", URL: "https://example.com/f2.jpg"},
	}, sd25YgModel), "首帧只收一张")
}

// 素材合计上限 50（文档只给了合计这一个数，不发明分类型限制）。
func TestSd25YgTotalMediaLimit(t *testing.T) {
	media := make([]relaycommon.TaskMedia, 0, 51)
	for i := 0; i < 51; i++ {
		media = append(media, relaycommon.TaskMedia{
			Type: "reference_image",
			URL:  "https://example.com/x.jpg",
		})
	}
	err := validateMedia(media, sd25YgModel)
	require.Error(t, err, "51 项应超合计上限")
	require.Contains(t, err.Error(), "50")

	require.NoError(t, validateMedia(media[:50], sd25YgModel), "50 项刚好在上限内")
}

// 有参考视频时不套「生成 ≤15 秒」那条 wan3.0-video 约束。
// 对照组：同一套素材 + 30 秒，标准版必须仍被 15 秒闸门拦下。
func TestSd25YgGenerationNotCappedWithReferenceVideo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	media := []relaycommon.TaskMedia{
		{Type: "reference_video", URL: "https://example.com/b.mp4"},
	}
	require.True(t, hasReferenceVideo(media))
	for _, generation := range []int{15, 20, 30} {
		context, _ := gin.CreateTestContext(httptest.NewRecorder())
		context.Set("task_request", sd25YgReq(generation, "720P", ""))
		require.Nil(t, validateGenerationSecondsWithReferenceVideo(context, media, generation),
			"sd2.5-yg 上游允许 4–30 秒带参考视频，%d 秒不得本地 400", generation)
	}
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Set("task_request", relaycommon.TaskSubmitReq{Model: videoModel})
	require.NotNil(t, validateGenerationSecondsWithReferenceVideo(context, media, 30),
		"wan3.0-video 的「有参考视频 ≤15 秒」闸门必须仍然有效")
}

// 两档同价 → size 倍率恒 1。定价三处成对（ModelPrice 4.5/7.3 + 倍率 + 档位表）。
// 两档逐档定价：480P ¥4.50（基准）→ 720P ¥5.00（倍率 5.0/4.5）。
func TestSd25YgRatioTableConsistent(t *testing.T) {
	require.Len(t, sd25YgResolutions, 2, "上游只有 480p / 720p 两档")
	require.Equal(t, 1.0, resolutionRatioForModel(sd25YgModel, "480P"),
		"480P 是基准档（最低价）")
	require.InDelta(t, 5.0/4.5, resolutionRatioForModel(sd25YgModel, "720P"), 1e-12,
		"720P 倍率必须是 5.00/4.50")
}

// 定价成对关系：ModelPrice（4.50 基准）× 720P 倍率 = 5.00。
// 任何一处改价另一处不改，这条就会报。
func TestSd25YgPriceMath(t *testing.T) {
	const basePrice = 4.5
	const want720 = 5.0
	require.InDelta(t, want720, basePrice*resolutionRatioForModel(sd25YgModel, "720P"), 1e-12,
		"480P ¥4.50 + 倍率 5/4.5 应当等于 720P ¥5.00")
	require.InDelta(t, basePrice, basePrice*resolutionRatioForModel(sd25YgModel, "480P"), 1e-12)
}

// 画幅表与上游文档一致：有 21:9，没有 adaptive / auto。
func TestSd25YgRatioTableMatchesDoc(t *testing.T) {
	require.Contains(t, sd25YgRatios, "21:9")
	require.NotContains(t, sd25YgRatios, "adaptive")
	require.NotContains(t, sd25YgRatios, "auto")
	require.Equal(t, "16:9", sd25YgDefaultRatio)
}

// 模型清单必须与上游 /v1/models 一致：sd2.5-yg 在列。
func TestSd25YgInModelList(t *testing.T) {
	require.Contains(t, ModelList, "sd2.5-yg")
}
