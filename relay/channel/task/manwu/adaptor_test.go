package manwu

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixedModelInfo() *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:    constant.ChannelTypeManwu,
			ChannelBaseUrl: "https://arcreel.example.com",
			ApiKey:         "sk-manwu-test",
		},
		// PublicTaskID 经由嵌入的 *TaskRelayInfo 提升，nil 会导致 panic，
		// 生产环境由框架初始化，测试夹具必须显式补上。
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{PublicTaskID: "task_public001"},
		OriginModelName: ModelName,
	}
}

func postVideoCtx(t *testing.T, body string) (*gin.Context, *relaycommon.RelayInfo, *TaskAdaptor) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	info := fixedModelInfo()
	a := &TaskAdaptor{}
	a.Init(info)
	return c, info, a
}

// Init 必须从渠道元信息装配 baseURL/apiKey，未配置 BaseURL 时兜底 ArcReel 生产地址。
func TestInitFillsChannelMeta(t *testing.T) {
	a := &TaskAdaptor{}
	a.Init(fixedModelInfo())
	assert.Equal(t, constant.ChannelTypeManwu, a.ChannelType)
	assert.Equal(t, "https://arcreel.example.com", a.baseURL)
	assert.Equal(t, "sk-manwu-test", a.apiKey)

	fallback := &TaskAdaptor{}
	fallback.Init(&relaycommon.RelayInfo{
		ChannelMeta:   &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeManwu, ApiKey: "k"},
		TaskRelayInfo: &relaycommon.TaskRelayInfo{},
	})
	assert.Equal(t, baseURLDefault, fallback.baseURL)

	// 查询/轮询路径拿到的 adaptor 可能未经过 Init，不得 panic。
	noInit := &TaskAdaptor{}
	noInit.Init(nil)
	assert.Empty(t, noInit.baseURL)
}

// 最小合法请求：仅 model + prompt，其余走缺省（时长 15、比例 16:9、自动幂等键）。
func TestValidateAcceptsMinimalRequest(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"一只猫在屋顶奔跑"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	assert.Equal(t, constant.TaskActionGenerate, info.Action)

	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, "一只猫在屋顶奔跑", req.Prompt)
	assert.Equal(t, 15, req.Duration)
	assert.Equal(t, "16:9", req.Ratio)
	assert.Empty(t, req.Images)
	assert.True(t, strings.HasPrefix(req.IdempotencyKey, "manwu-"))
}

// Seedance 2.5 是独立公开模型：缺省时长固定为 30 秒，分辨率固定为 720p。
func TestValidateAcceptsSeedance25FixedSpec(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.5","prompt":"hi","resolution":"720P"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, "seedance-2.5", req.Model)
	assert.Equal(t, 30, req.Duration)
	assert.Equal(t, "16:9", req.Ratio)
}

func TestValidateRejectsSeedance25VariableSpec(t *testing.T) {
	cases := map[string]struct {
		body string
		code string
	}{
		"duration is not fixed":   {`{"model":"seedance-2.5","prompt":"hi","duration":15}`, "invalid_duration"},
		"seconds is not fixed":    {`{"model":"seedance-2.5","prompt":"hi","seconds":"10"}`, "invalid_duration"},
		"resolution is not fixed": {`{"model":"seedance-2.5","prompt":"hi","resolution":"1080p"}`, "invalid_request"},
	}
	for name, tc := range cases {
		c, info, a := postVideoCtx(t, tc.body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, name)
		assert.Equal(t, tc.code, taskErr.Code, name)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, name)
	}
}

// 字段别名与宽容解析：seconds 字符串形态、size 首选、images 兜底、自带幂等键保留。
func TestValidateResolvesAliases(t *testing.T) {
	c, info, a := postVideoCtx(t, `{
		"model":"seedance-2.0","prompt":"hi",
		"seconds":"15","aspect_ratio":"9:16",
		"images":["https://a.example/1.png"],
		"idempotency_key":"my-key"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, 15, req.Duration)
	assert.Equal(t, "9:16", req.Ratio)
	assert.Equal(t, []string{"https://a.example/1.png"}, req.Images)
	assert.Equal(t, "my-key", req.IdempotencyKey)

	// size 优先于 ratio；input_reference 优先于 images；duration 数字形态。
	c2, info2, a2 := postVideoCtx(t, `{
		"model":"seedance-2.0","prompt":"hi",
		"duration":10,"size":"1:1","ratio":"9:16",
		"input_reference":["https://a.example/1.png"],"images":["https://b.example/2.png"]}`)
	require.Nil(t, a2.ValidateRequestAndSetAction(c2, info2))
	req2, err := getNormalizedRequest(c2)
	require.NoError(t, err)
	assert.Equal(t, 10, req2.Duration)
	assert.Equal(t, "1:1", req2.Ratio)
	assert.Equal(t, []string{"https://a.example/1.png"}, req2.Images)
}

// dola 官网真机验证支持 10 张参考图，中转层按官网口径放行（11 张起拒绝）。
func TestValidateAcceptsTenReferenceImages(t *testing.T) {
	imgs := `["https://a.example/1.png","https://a.example/2.png","https://a.example/3.png","https://a.example/4.png","https://a.example/5.png","https://a.example/6.png","https://a.example/7.png","https://a.example/8.png","https://a.example/9.png","https://a.example/10.png"]`
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"hi","input_reference":`+imgs+`}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	require.Len(t, req.Images, 10)
}

// 非法组合必须在本地拦截，错误码指明原因（上游 ArcReel 对非法时长会静默回落 15，
// 厂商侧必须显式拒绝，避免计费与实际生成时长脱节）。
func TestValidateRejectsIllegalRequests(t *testing.T) {
	elevenImgs := `["https://a.example/1.png","https://a.example/2.png","https://a.example/3.png","https://a.example/4.png","https://a.example/5.png","https://a.example/6.png","https://a.example/7.png","https://a.example/8.png","https://a.example/9.png","https://a.example/10.png","https://a.example/11.png"]`
	cases := map[string]struct {
		body string
		code string
	}{
		"wrong model":        {`{"model":"kling-v1","prompt":"hi"}`, "invalid_model"},
		"empty model":        {`{"prompt":"hi"}`, "invalid_model"},
		"empty prompt":       {`{"model":"seedance-2.0","prompt":"   "}`, "invalid_request"},
		"bad json":           {`{`, "invalid_request"},
		"seconds over range": {`{"model":"seedance-2.0","prompt":"hi","seconds":20}`, "invalid_duration"},
		"duration below min": {`{"model":"seedance-2.0","prompt":"hi","duration":4}`, "invalid_duration"},
		"duration 30":        {`{"model":"seedance-2.0","prompt":"hi","duration":30}`, "invalid_duration"},
		"seconds malformed":  {`{"model":"seedance-2.0","prompt":"hi","seconds":"abc"}`, "invalid_duration"},
		"seconds float":      {`{"model":"seedance-2.0","prompt":"hi","seconds":10.5}`, "invalid_duration"},
		"ratio not allowed":  {`{"model":"seedance-2.0","prompt":"hi","ratio":"16:10"}`, "invalid_ratio"},
		"too many images":    {`{"model":"seedance-2.0","prompt":"hi","input_reference":` + elevenImgs + `}`, "invalid_input_reference"},
		"non http url":       {`{"model":"seedance-2.0","prompt":"hi","input_reference":["ftp://a.example/x.png"]}`, "invalid_input_reference"},
		"url without host":   {`{"model":"seedance-2.0","prompt":"hi","input_reference":["not-a-url"]}`, "invalid_input_reference"},
	}
	for name, tc := range cases {
		c, info, a := postVideoCtx(t, tc.body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, name)
		assert.Equal(t, tc.code, taskErr.Code, name)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, name)
	}
}

// ── 丢图事故修复（2026-10-22，真实单 gen-bb57f7f1cd19c75326cf5b78）──
//
// 事故链：客户端传了参考图，但字段名不在白名单（只有 input_reference / images）
// → adaptor 静默丢弃 → 建单载荷里没有 inputs → Worker/官网收到「提示词引用 @图N、
// 但一张图都没有」→ 官网回「参考资源 图 1（老年）当前不存在」，额度照烧。
//
// 三层修复：new-api 入口（别名 + 不静默 + 提示词引用覆盖度）、ArcReel 建单、
// Worker 提交前。每一层都必须**响亮地拒**，不能把缺图任务放出去。

// 参考图字段别名：客户端用什么字段名都要认，且记录来源字段名（可观测性）。
func TestValidateAcceptsReferenceImageFieldAliases(t *testing.T) {
	cases := map[string]string{
		"input_reference":  `"input_reference":["https://a.example/1.png"]`,
		"images":           `"images":["https://a.example/1.png"]`,
		"image":            `"image":"https://a.example/1.png"`,
		"image_url":        `"image_url":"https://a.example/1.png"`,
		"image_urls":       `"image_urls":["https://a.example/1.png"]`,
		"reference_image":  `"reference_image":"https://a.example/1.png"`,
		"reference_images": `"reference_images":["https://a.example/1.png"]`,
		"input_images":     `"input_images":["https://a.example/1.png"]`,
	}
	for name, field := range cases {
		c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"hi",`+field+`}`)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), name)
		req, err := getNormalizedRequest(c)
		require.NoError(t, err, name)
		assert.Equal(t, []string{"https://a.example/1.png"}, req.Images, name)
		// 来源字段名必须落进规范化请求：new-api 不留存原始请求体，排查丢图时
		// 唯一的证据就是这一行（事故当时完全查不到客户端传了什么）。
		assert.Equal(t, name, req.ReferenceSource, name)
		assert.Equal(t, 1, req.ReferenceCount, name)
	}
}

// camelCase 字段名必须一样接住（2026-10-22 丢图事故的同类变种）。
//
// 为什么单独一组：Go 的 encoding/json 匹配 json tag 时**忽略大小写但不忽略下划线**
// ——「referenceImages」匹配不上 tag「reference_images」。而 JS/TS 生态的客户端
// 默认就是 camelCase，于是这类请求的图会被**静默丢弃** → 建单无图 →
// 官网回「参考资源 图 N 当前不存在」，额度照烧。
func TestValidateAcceptsCamelCaseReferenceImageFields(t *testing.T) {
	cases := map[string]string{
		"inputReference":  `"inputReference":["https://a.example/1.png"]`,
		"imageUrl":        `"imageUrl":"https://a.example/1.png"`,
		"imageUrls":       `"imageUrls":["https://a.example/1.png"]`,
		"referenceImage":  `"referenceImage":"https://a.example/1.png"`,
		"referenceImages": `"referenceImages":["https://a.example/1.png"]`,
		"inputImages":     `"inputImages":["https://a.example/1.png"]`,
	}
	for name, field := range cases {
		c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"hi",`+field+`}`)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), name)
		req, err := getNormalizedRequest(c)
		require.NoError(t, err, name)
		assert.Equal(t, []string{"https://a.example/1.png"}, req.Images, name)
		assert.Equal(t, name, req.ReferenceSource, name)
		assert.Equal(t, 1, req.ReferenceCount, name)
	}
}

// 解析失败必须报错：旧实现 parseStringList 两种形态都失败就**静默返回 nil**，
// 于是 ["https://a.png", 123] 这种混合数组会把整组图丢掉，建单变成「无图」。
func TestValidateRejectsMalformedReferenceImages(t *testing.T) {
	cases := map[string]string{
		"mixed array":  `{"model":"seedance-2.0","prompt":"hi","input_reference":["https://a.example/1.png",123]}`,
		"number":       `{"model":"seedance-2.0","prompt":"hi","input_reference":123}`,
		"boolean":      `{"model":"seedance-2.0","prompt":"hi","images":true}`,
		"nested array": `{"model":"seedance-2.0","prompt":"hi","images":[["https://a.example/1.png"]]}`,
		"object":       `{"model":"seedance-2.0","prompt":"hi","images":{"foo":"bar"}}`,
	}
	for name, body := range cases {
		c, info, a := postVideoCtx(t, body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, name)
		assert.Equal(t, "invalid_input_reference", taskErr.Code, name)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, name)
	}
}

// ── 拒绝原因必须可区分（2026-10-23）──
//
// 「参考图相关的失败」过去全叫 `invalid_input_reference`：张数超上限、非 http URL、
// 字段形态解析失败、提示词引用数不足 —— 四件完全不同的事共用一个错误码，
// 排查时只能去翻 message 文本猜。现在 message 里必须带稳定的 reason 标识，
// 客户端与日志都能机器可读地分辨「是图太多」还是「是图丢了」。
//
// ⚠️ 错误码本身**保持不变**（invalid_input_reference）：客户端可能按 code 分支处理，
// 改码是破坏性变更。reason 追加在 message 末尾，原文案前缀不动。

func TestValidateRejectsWithDistinguishableReason(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		reason string
	}{
		{
			name:   "too many images",
			body:   `{"model":"seedance-2.0","prompt":"hi","input_reference":` + manyImages(11) + `}`,
			reason: "reference_images_too_many",
		},
		{
			name:   "not http url",
			body:   `{"model":"seedance-2.0","prompt":"hi","input_reference":["ftp://a.example/1.png"]}`,
			reason: "reference_image_not_http_url",
		},
		{
			name:   "malformed field",
			body:   `{"model":"seedance-2.0","prompt":"hi","input_reference":["https://a.example/1.png",123]}`,
			reason: "reference_image_parse_failed",
		},
		{
			name:   "prompt references more than provided",
			body:   `{"model":"seedance-2-5","prompt":"用 @图片1 @图片2 的构图","input_reference":["https://a.example/1.png"]}`,
			reason: "prompt_reference_coverage_mismatch",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, info, a := postVideoCtx(t, tc.body)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, tc.name)
			// 旧码不变：客户端按 code 分支的逻辑不能被打断。
			assert.Equal(t, "invalid_input_reference", taskErr.Code, tc.name)
			assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, tc.name)
			// reason 必须能被机器读到。
			assert.Contains(t, taskErr.Message, "reason="+tc.reason, tc.name)
		})
	}
}

func manyImages(n int) string {
	items := make([]string, 0, n)
	for i := 0; i < n; i++ {
		items = append(items, `"https://a.example/`+strconv.Itoa(i)+`.png"`)
	}
	return "[" + strings.Join(items, ",") + "]"
}

// 提示词引用了参考图（位置式 @图N / @图片N）但一个都没传 → 建单前 400。
// 不拦就是让官网去报「参考资源 图 1 当前不存在」：额度照烧、用户白等。
func TestValidateRejectsPromptReferencesWithoutImages(t *testing.T) {
	cases := map[string]string{
		"position style": `{"model":"seedance-2-5","prompt":"【人物锁定】严格使用参考图。@图2/@图1/@图3"}`,
		"official style": `{"model":"seedance-2-5","prompt":"用 @图片1 的人物"}`,
	}
	for name, body := range cases {
		c, info, a := postVideoCtx(t, body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, name)
		assert.Equal(t, "invalid_input_reference", taskErr.Code, name)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, name)
	}
}

// 引用 3 张只带 1 张 → 同样 400（位置绑定：@图3 没有对应素材）。
func TestValidateRejectsPromptReferencesWithTooFewImages(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"用 @图1 @图2 @图3 的构图","input_reference":["https://a.example/1.png"]}`)
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_input_reference", taskErr.Code)
	assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
}

// 不误伤：引用张数 ≤ 实际张数、以及根本没有引用，都必须放行。
func TestValidateAcceptsPromptReferencesCoveredByImages(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"用 @图1 @图2 的构图","input_reference":["https://a.example/1.png","https://a.example/2.png"]}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	c2, info2, a2 := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"一只猫在屋顶奔跑"}`)
	require.Nil(t, a2.ValidateRequestAndSetAction(c2, info2))

	// @图灵 / @图片（无编号）/ 正文里的「参考图1中的人物」都不是引用标记。
	c3, info3, a3 := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"致敬 @图灵 的人物，参考图1中的人物"}`)
	require.Nil(t, a3.ValidateRequestAndSetAction(c3, info3))
}

// BuildRequestBody 必须映射成 ArcReel 建单载荷：platformId/outputMode/videoParams/inputs/idempotencyKey。
func TestBuildRequestBodyMapsArcReelPayload(t *testing.T) {
	c, info, a := postVideoCtx(t, `{
		"model":"seedance-2.0","prompt":"hi","seconds":10,"size":"1:1",
		"input_reference":["https://a.example/1.png","https://a.example/2.png"],
		"idempotency_key":"key-1"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	assert.Equal(t, PlatformID, payload["platformId"])
	assert.Equal(t, OutputModeVideo, payload["outputMode"])
	videoPayload, ok := payload["videoParams"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "seedance-2.0", videoPayload["model"])
	assert.Equal(t, "hi", payload["prompt"])
	assert.Equal(t, "key-1", payload["idempotencyKey"])

	vp, ok := payload["videoParams"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "1:1", vp["ratio"])
	assert.Equal(t, float64(10), vp["duration"])

	inputs, ok := payload["inputs"].([]any)
	require.True(t, ok)
	require.Len(t, inputs, 2)
	first, ok := inputs[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, InputTypeImage, first["type"])
	assert.Equal(t, "https://a.example/1.png", first["url"])
}

func TestBuildRequestBodyMapsSeedance25FixedPayload(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.5","prompt":"hi","duration":30}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	videoPayload, ok := payload["videoParams"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "seedance-2.5", videoPayload["model"])
	assert.Equal(t, float64(30), videoPayload["duration"])
	assert.Equal(t, "720p", videoPayload["resolution"])
}

// 2026-12-17 起 seedance-2-5 改投 2.5 Flash（固定 720p）：只收 720P，其它分辨率 400。
func TestBuildRequestBodyForwardsDoubaoSupportedResolution(t *testing.T) {
	for _, raw := range []string{"720P", "720p"} {
		t.Run(raw, func(t *testing.T) {
			c, info, a := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"hi","seconds":30,"resolution":"`+raw+`"}`)
			require.Nil(t, a.ValidateRequestAndSetAction(c, info))

			reader, err := a.BuildRequestBody(c, info)
			require.NoError(t, err)
			data, err := io.ReadAll(reader)
			require.NoError(t, err)

			var payload map[string]any
			require.NoError(t, json.Unmarshal(data, &payload))
			videoPayload, ok := payload["videoParams"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "720p", videoPayload["resolution"])
		})
	}
	for _, raw := range []string{"480P", "1080P"} {
		t.Run(raw+" rejected", func(t *testing.T) {
			c, info, a := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"hi","seconds":30,"resolution":"`+raw+`"}`)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, "seedance-2-5 已改投固定 720p 的 2.5 Flash，%s 必须被拒", raw)
			assert.Equal(t, "invalid_resolution", taskErr.Code)
		})
	}
}

// 2026-12-17 起 seedance-2-5 改投 2.5 Flash（固定 720p）：未传分辨率时补唯一规格 720p。
func TestBuildRequestBodyDoubaoResolutionFixed720pWhenAbsent(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"hi","seconds":30}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	videoPayload, ok := payload["videoParams"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "720p", videoPayload["resolution"], "未传分辨率应补 2.5 Flash 唯一规格 720p")
}

// 无参考图时 inputs 必须整体省略（omitempty），时长缺省时显式下发 15（与上游兜底口径一致）。
func TestBuildRequestBodyOmitsEmptyInputs(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"hi"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	_, hasInputs := payload["inputs"]
	assert.False(t, hasInputs)

	vp, ok := payload["videoParams"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, float64(defaultDuration), vp["duration"])
	assert.Equal(t, defaultRatio, vp["ratio"])
}

// EstimateBilling 必须返回 nil：seedance-2.0 按次计费（¥1.5/次），
// 带 seconds 倍率也不改变固定价格。
func TestEstimateBillingIsPerCall(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"hi","seconds":10}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	assert.Nil(t, a.EstimateBilling(c, info))
	assert.Nil(t, a.EstimateBilling(nil, nil))

	emptyC, _ := gin.CreateTestContext(httptest.NewRecorder())
	assert.Nil(t, a.EstimateBilling(emptyC, info))
}

// ParseTaskResult 状态映射全分支（状态大小写不敏感）。
func TestParseTaskResultStatusMapping(t *testing.T) {
	a := &TaskAdaptor{}

	queued, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"queued"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusQueued, queued.Status)
	assert.Equal(t, taskcommon.ProgressQueued, queued.Progress)

	inProgressStates := []string{
		"assigned", "accepted", "submitting",
		"provider_running", "provider_succeeded", "url_validating",
	}
	for _, state := range inProgressStates {
		res, err := a.ParseTaskResult([]byte(fmt.Sprintf(`{"jobId":"job-1","status":%q}`, state)))
		require.NoError(t, err, state)
		assert.Equal(t, model.TaskStatusInProgress, res.Status, state)
		assert.Equal(t, taskcommon.ProgressInProgress, res.Progress, state)
	}

	ready, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"ready","sourceUrl":"https://cdn.example/v.mp4"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusSuccess, ready.Status)
	assert.Equal(t, "https://cdn.example/v.mp4", ready.Url)

	// source_url 别名 + 状态大小写不敏感。
	readyAlt, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"READY","source_url":"https://cdn.example/alt.mp4"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusSuccess, readyAlt.Status)
	assert.Equal(t, "https://cdn.example/alt.mp4", readyAlt.Url)

	failed, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"failed","error":"生成超时"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusFailure, failed.Status)
	assert.Equal(t, "生成超时", failed.Reason)

	unavailable, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"url_unavailable"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusFailure, unavailable.Status)
	assert.Equal(t, reasonOutputUnavailable, unavailable.Reason)

	// 管理员手动取消时填了失败说明 → 透传上游 error，不再写死「任务已取消」。
	cancelled, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"cancelled","error":"用户取消"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusFailure, cancelled.Status)
	assert.Equal(t, "用户取消", cancelled.Reason)

	// 默认零变化：上游没给说明时仍回落「任务已取消」。
	cancelledNoReason, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"cancelled"}`))
	require.NoError(t, err)
	assert.Equal(t, reasonCancelled, cancelledNoReason.Reason)

	for _, state := range []string{"unknown", "some_future_state", ""} {
		res, err := a.ParseTaskResult([]byte(fmt.Sprintf(`{"jobId":"job-1","status":%q}`, state)))
		require.NoError(t, err, state)
		assert.Equal(t, model.TaskStatusUnknown, res.Status, state)
	}

	_, err = a.ParseTaskResult([]byte(`not json`))
	require.Error(t, err)
}

// DoResponse：200 响应宽容解析 jobId / id，回显 PublicTaskID，异常响应报明确错误。
func TestDoResponse(t *testing.T) {
	newCtx := func() (*gin.Context, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		return c, w
	}
	doRequest := func(t *testing.T, handler http.HandlerFunc) *http.Response {
		t.Helper()
		srv := httptest.NewServer(handler)
		t.Cleanup(srv.Close)
		resp, err := http.Get(srv.URL)
		require.NoError(t, err)
		return resp
	}

	// jobId 字段。
	c, w := newCtx()
	resp := doRequest(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		fmt.Fprint(rw, `{"jobId":"job-abc","status":"queued"}`)
	})
	a := &TaskAdaptor{}
	taskID, data, taskErr := a.DoResponse(c, resp, fixedModelInfo())
	require.Nil(t, taskErr)
	_ = resp.Body.Close()
	assert.Equal(t, "job-abc", taskID)
	assert.Contains(t, string(data), "job-abc")
	assert.Equal(t, http.StatusOK, w.Code)
	var ov map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &ov))
	assert.Equal(t, "task_public001", ov["id"])
	assert.Equal(t, "task_public001", ov["task_id"])
	assert.Equal(t, ModelName, ov["model"])

	// id 别名字段。
	c2, _ := newCtx()
	resp2 := doRequest(t, func(rw http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(rw, `{"id":"job-xyz"}`)
	})
	taskID2, _, taskErr2 := a.DoResponse(c2, resp2, fixedModelInfo())
	require.Nil(t, taskErr2)
	_ = resp2.Body.Close()
	assert.Equal(t, "job-xyz", taskID2)

	// 缺失任务 ID。
	c3, _ := newCtx()
	resp3 := doRequest(t, func(rw http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(rw, `{"status":"queued"}`)
	})
	_, _, taskErr3 := a.DoResponse(c3, resp3, fixedModelInfo())
	require.NotNil(t, taskErr3)
	_ = resp3.Body.Close()
	assert.Equal(t, "invalid_response", taskErr3.Code)

	// 非 JSON 响应。
	c4, _ := newCtx()
	resp4 := doRequest(t, func(rw http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(rw, `not json`)
	})
	_, _, taskErr4 := a.DoResponse(c4, resp4, fixedModelInfo())
	require.NotNil(t, taskErr4)
	_ = resp4.Body.Close()
	assert.Equal(t, "unmarshal_response_body_failed", taskErr4.Code)

	// 条件路由改派过：提交响应的 model 必须是**客户请求的源模型**。
	// 提交响应是客户第一眼看到的东西，回显目标模型等于当场把改派告诉他。
	// 2026-10-30 实机 30 秒任务实测漏过一次（回显了 seedance-2-5）。
	c5, w5 := newCtx()
	resp5 := doRequest(t, func(rw http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(rw, `{"jobId":"job-routed"}`)
	})
	routed := fixedModelInfo()
	routed.OriginModelName = "seedance-2-5"    // 实际执行的目标模型
	routed.RouteOriginModel = "seedance2.5-特惠" // 客户请求的源模型
	_, _, taskErr5 := a.DoResponse(c5, resp5, routed)
	require.Nil(t, taskErr5)
	_ = resp5.Body.Close()
	var routedOv map[string]any
	require.NoError(t, json.Unmarshal(w5.Body.Bytes(), &routedOv))
	assert.Equal(t, "seedance2.5-特惠", routedOv["model"], "改派后必须回显源模型")
}

// FetchTask：GET {base}/api/v1/remote-generation/jobs/{id}，Bearer 鉴权。
func TestFetchTask(t *testing.T) {
	// FetchTask 经 service.GetHttpClientWithProxy 取全局 client，
	// 该 client 由 main 启动时的 InitHttpClient 初始化，测试环境必须显式补上。
	service.InitHttpClient()

	var gotPath, gotAuth, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotAccept = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"jobId":"job-123","status":"queued"}`)
	}))
	defer srv.Close()

	a := &TaskAdaptor{}
	resp, err := a.FetchTask(srv.URL, "sk-poll", map[string]any{"task_id": "job-123"}, "")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/remote-generation/jobs/job-123", gotPath)
	assert.Equal(t, "Bearer sk-poll", gotAuth)
	assert.Equal(t, "application/json", gotAccept)
	assert.Contains(t, string(body), "queued")

	// 缺失 task_id 必须报错，而不是请求一个无效 URL。
	_, err = a.FetchTask(srv.URL, "sk-poll", map[string]any{}, "")
	require.Error(t, err)

	// task_id 做路径转义，防止特殊字符拼接越界。
	_, err = a.FetchTask(srv.URL, "sk-poll", map[string]any{"task_id": "a b/c"}, "")
	require.NoError(t, err)
}

func TestModelListAndChannelName(t *testing.T) {
	a := &TaskAdaptor{}
	assert.Equal(t, []string{
		"Nano Banana Pro",
		// 豆包系图片两个模型（2026-11-07 上架）：公开名 = 官网显示名。
		// ⚠️ sort.Strings 按字节序排：大写在小写前、空格在前 —— 这里按实际
		// 排序结果写死，改名时要同步。
		"Seedream 4.5",
		"Seedream 5.0 Flash",
		// CapCut（剪映国际版）五个公开模型（2026-11-13 接入，同日扩到 5 档）。
		// ⚠️ 与豆包 `seedance-2.0fast` 形近但不同物，两者不互为别名。
		"cp-seedance-2.0",
		"cp-seedance-2.0fast",
		"cp-seedance-2.0mini",
		"cp-seedance-2.5",
		// ⚠️ 排序：`cp-seedance-2.5` 是 `cp-seedance-2.5flash` 的**前缀**，
		// 按字节序短名在前。加新档时要同步这里的顺序。
		"cp-seedance-2.5flash",
		// ElevenLabs（2026-11-21 上架，只一档）：公开名带 el- 前缀，
		// 与 CapCut 的 cp-seedance-2.5flash **不是别名**（不同官网、不同价）。
		"el-gemini-1.2flash",
		"el-seedance-2.0mini",
		"el-seedance-2.5",
		"gemini-web-video",
		"jimeng-video-reverse",
		// 2026-11-22 上架两档：公开名用 sd- 中性前缀（模型 id 对用户可见，
		// 前缀不透露渠道）。与 cp-/el-/豆包短名均不是别名（不同官网、不同价）。
		"sd-seedance-2.0",
		"sd-seedance-2.0fast",
		// 2026-12-19 新增豆包 2.0 Mini（¥0.06/秒、480p/720p、4–15 秒）：
		// 字节序：`sd-seedance-2.0` / `sd-seedance-2.0fast` 之后、`sd-seedance-2.5` 之前。
		"sd-seedance-2.0mini",
		// 2026-11-25 上架 Higgsfield 的 Seedance 2.5（¥0.25/秒、分辨率固定 720p）。
		// 字节序：`sd-seedance-2.0*` 在前，`sd-seedance-2.5` 在后。
		"sd-seedance-2.5",
		"seedance-2-0",
		"seedance-2-5",
		// 2026-11-22 上架（2026-11-23 改为按条 ¥4.0、4–30s、固定 720p）。
		// ⚠️ 字节序：`seedance-2-5` 是 `seedance-2-5-flash` 的前缀，短名在前；
		//   另一个近名是 CapCut 的 `cp-seedance-2.5flash`（不同官网、不同价，不互为别名）。
		"seedance-2-5-flash",
		"seedance-2.0",
		"seedance-2.0fast",
		"seedance-2.5",
		// TikTok 图片（2026-12-28 接入）：公开名 tk-seedream-4.5，¥0.2/张、每次仅 1 张、
		// 仅文生图（无比例/分辨率/时长）。字节序在 tk-symphony 之前（e < y）。
		"tk-seedream-4.5",
		// TikTok Symphony（2026-11-15 接入）：公开名不用 cp- 前缀
		//（那是 CapCut/剪映国际版的身份），字节序在 seedance-* 之后、wan-* 之前。
		"tk-symphony-1.5pro",
		// 改名前后两个公开名都在：新名上广场，旧名只保可调用
		//（ModelWan3TeHuiLegacy 的注释里写了清理条件）。
		"wan-3.0-无限",
		"wan-3.0-特惠",
		"wan2.7-图生",
		"wan2.7-编辑",
	}, a.GetModelList())
	assert.Equal(t, ChannelName, a.GetChannelName())
}

// 2026-10-12 豆包官网两个公开名去掉 `db-` 前缀：db-seedance-2-0 → seedance-2.0fast、
// db-seedance-2-5 → seedance-2-5。旧名必须彻底下线（400），否则客户端改了一半名字
// 会静默走到旧计费口径。
func TestDoubaoOldPublicNamesAreRejected(t *testing.T) {
	for _, retired := range []string{"db-seedance-2-0", "db-seedance-2-5"} {
		_, ok := SpecFor(retired)
		assert.False(t, ok, "旧公开名 %s 必须从路由表移除", retired)

		c, info, a := postVideoCtx(t, fmt.Sprintf(`{"model":%q,"prompt":"x"}`, retired))
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, retired)
		assert.Equal(t, "invalid_model", taskErr.Code, retired)
	}
}

// ── 多模型路由 ──

func TestSpecForRoutesEveryModel(t *testing.T) {
	dola, ok := SpecFor(ModelDola)
	require.True(t, ok)
	assert.Equal(t, PlatformID, dola.PlatformID)
	assert.Equal(t, OutputModeVideo, dola.OutputMode)
	assert.Equal(t, kindDolaVideo, dola.Kind)

	dola25, ok := SpecFor(ModelDola25)
	require.True(t, ok)
	assert.Equal(t, PlatformID, dola25.PlatformID)
	assert.Equal(t, OutputModeVideo, dola25.OutputMode)
	assert.Equal(t, kindDola25Video, dola25.Kind)

	// 豆包官网两个模型：与 dola 同为 Seedance 系但**独立平台**，必须路由到
	// doubao + doubao_video kind（2026-10-08 用户定稿：只放开 2.5 与 2.0 Fast）。
	doubao25, ok := SpecFor(ModelDoubao25)
	require.True(t, ok)
	assert.Equal(t, PlatformIDDoubao, doubao25.PlatformID)
	assert.Equal(t, OutputModeVideo, doubao25.OutputMode)
	assert.Equal(t, kindDoubaoVideo, doubao25.Kind)

	doubaoFast, ok := SpecFor(ModelDoubao20Fast)
	require.True(t, ok)
	assert.Equal(t, PlatformIDDoubao, doubaoFast.PlatformID)
	assert.Equal(t, OutputModeVideo, doubaoFast.OutputMode)
	assert.Equal(t, kindDoubaoVideo, doubaoFast.Kind)

	veo, ok := SpecFor(ModelVideo)
	require.True(t, ok)
	assert.Equal(t, PlatformIDGemini, veo.PlatformID)
	assert.Equal(t, OutputModeVideo, veo.OutputMode)
	assert.Equal(t, kindVeoVideo, veo.Kind)

	image, ok := SpecFor(ModelImage)
	require.True(t, ok)
	assert.Equal(t, PlatformIDImage, image.PlatformID)
	assert.Equal(t, OutputModeImage, image.OutputMode)
	assert.Equal(t, kindImage, image.Kind)

	reverse, ok := SpecFor(ModelReverse)
	require.True(t, ok)
	assert.Equal(t, PlatformIDJimeng, reverse.PlatformID)
	assert.Equal(t, OutputModeText, reverse.OutputMode)
	assert.Equal(t, kindReverse, reverse.Kind)

	// 未知模型必须 miss（不能默默落到 dola）。
	_, ok = SpecFor("veo-3.1-generate-preview")
	assert.False(t, ok, "官方 Gemini 模型名不得被本渠道误接")
	_, ok = SpecFor("")
	assert.False(t, ok)
}

// ── Nano Banana Pro ──

func TestValidateImageAcceptsMinimal(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"Nano Banana Pro","prompt":"一只柴犬"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, kindImage, req.Kind)
	assert.Equal(t, defaultImageCount, req.Count, "缺省出 1 张")
	assert.Equal(t, defaultRatio, req.Ratio)

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	assert.Equal(t, PlatformIDImage, payload["platformId"])
	assert.Equal(t, OutputModeImage, payload["outputMode"])

	ip, ok := payload["imageParams"].(map[string]any)
	require.True(t, ok, "图片任务必须走 imageParams")
	assert.Equal(t, float64(1), ip["count"])
	assert.Equal(t, defaultRatio, ip["aspectRatio"])
	_, hasVideoParams := payload["videoParams"]
	assert.False(t, hasVideoParams, "图片任务不得带 videoParams")
}

// 图片按张计费：n/count 都认，张数作为 n 倍率乘到 ¥0.3/张。
func TestImageCountDrivesBillingMultiplier(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"Nano Banana Pro","prompt":"猫","n":3}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	assert.Equal(t, map[string]float64{"n": 3}, a.EstimateBilling(c, info))

	c2, info2, a2 := postVideoCtx(t, `{"model":"Nano Banana Pro","prompt":"猫","count":"4","size":"9:16"}`)
	require.Nil(t, a2.ValidateRequestAndSetAction(c2, info2))
	assert.Equal(t, map[string]float64{"n": 4}, a2.EstimateBilling(c2, info2))

	req, err := getNormalizedRequest(c2)
	require.NoError(t, err)
	assert.Equal(t, 4, req.Count)
	assert.Equal(t, "9:16", req.Ratio)

	// 张数为 1 时不注入倍率（避免无意义的 quota 乘 1 误差）。
	c3, info3, a3 := postVideoCtx(t, `{"model":"Nano Banana Pro","prompt":"猫","n":1}`)
	require.Nil(t, a3.ValidateRequestAndSetAction(c3, info3))
	assert.Nil(t, a3.EstimateBilling(c3, info3))
}

// 图片参考图：支持 URL 列表，上限 10 张（与 dola 同上限）。
func TestImageRejectsIllegalRequests(t *testing.T) {
	cases := []struct {
		name string
		body string
		code string
	}{
		{"missing prompt", `{"model":"Nano Banana Pro"}`, "invalid_request"},
		{"count above cap", `{"model":"Nano Banana Pro","prompt":"x","n":11}`, "invalid_count"},
		{"count below one", `{"model":"Nano Banana Pro","prompt":"x","n":0}`, "invalid_count"},
		{"non integer count", `{"model":"Nano Banana Pro","prompt":"x","n":"many"}`, "invalid_count"},
		{"bad ratio", `{"model":"Nano Banana Pro","prompt":"x","ratio":"21:10"}`, "invalid_ratio"},
		{"data uri reference", `{"model":"Nano Banana Pro","prompt":"x","input_reference":"data:image/png;base64,AAAA"}`, "invalid_input_reference"},
		{"video seconds on image", `{"model":"Nano Banana Pro","prompt":"x","seconds":5}`, "invalid_request"},
		{"resolution on image", `{"model":"Nano Banana Pro","prompt":"x","resolution":"2k"}`, "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, info, a := postVideoCtx(t, tc.body)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, tc.name)
			assert.Equal(t, tc.code, taskErr.Code)
		})
	}

	// 10 张放行 / 11 张拒绝。
	okCtx, okInfo, okAdaptor := postVideoCtx(t, `{"model":"Nano Banana Pro","prompt":"x","input_reference":[
		"https://a.example/1.png","https://a.example/2.png","https://a.example/3.png","https://a.example/4.png","https://a.example/5.png",
		"https://a.example/6.png","https://a.example/7.png","https://a.example/8.png","https://a.example/9.png","https://a.example/10.png"]}`)
	require.Nil(t, okAdaptor.ValidateRequestAndSetAction(okCtx, okInfo))

	overCtx, overInfo, overAdaptor := postVideoCtx(t, `{"model":"Nano Banana Pro","prompt":"x","images":[
		"https://a.example/1.png","https://a.example/2.png","https://a.example/3.png","https://a.example/4.png","https://a.example/5.png","https://a.example/6.png",
		"https://a.example/7.png","https://a.example/8.png","https://a.example/9.png","https://a.example/10.png","https://a.example/11.png"]}`)
	taskErr := overAdaptor.ValidateRequestAndSetAction(overCtx, overInfo)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_input_reference", taskErr.Code)
}

// ── gemini-web-video ──

func TestVeoVideoRejectsUnsupportedParams(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"gemini-web-video","prompt":"海浪","ratio":"9:16"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, kindVeoVideo, req.Kind)
	assert.Equal(t, "9:16", req.Ratio)
	assert.Nil(t, a.EstimateBilling(c, info), "Veo 按次计费，不乘任何倍率")

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	assert.Equal(t, PlatformIDGemini, payload["platformId"])
	assert.Equal(t, OutputModeVideo, payload["outputMode"])

	// 官网无时长/分辨率/模型控件：Worker 会 fail-fast，这里提前 400。
	cases := []struct {
		name string
		body string
		code string
	}{
		{"seconds", `{"model":"gemini-web-video","prompt":"x","seconds":8}`, "invalid_request"},
		{"duration", `{"model":"gemini-web-video","prompt":"x","duration":5}`, "invalid_request"},
		{"resolution", `{"model":"gemini-web-video","prompt":"x","resolution":"1080p"}`, "invalid_request"},
		{"missing prompt", `{"model":"gemini-web-video"}`, "invalid_request"},
		{"bad ratio", `{"model":"gemini-web-video","prompt":"x","size":"4:2"}`, "invalid_ratio"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, info, a := postVideoCtx(t, tc.body)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, tc.name)
			assert.Equal(t, tc.code, taskErr.Code)
		})
	}
}

// ── jimeng-video-reverse ──

func TestReverseBuildsPromptModeJob(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"jimeng-video-reverse","input_reference":"https://cdn.example/clip.mp4"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	assert.Equal(t, PlatformIDJimeng, payload["platformId"])
	assert.Equal(t, OutputModeText, payload["outputMode"])

	_, hasVideoParams := payload["videoParams"]
	assert.False(t, hasVideoParams, "反解不得带 videoParams")
	_, hasImageParams := payload["imageParams"]
	assert.False(t, hasImageParams, "反解不得带 imageParams")

	inputs, ok := payload["inputs"].([]any)
	require.True(t, ok)
	require.Len(t, inputs, 1, "ArcReel 要求反解恰好 1 个参考视频")
	first, ok := inputs[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, InputTypeVideo, first["type"])
	assert.Equal(t, "https://cdn.example/clip.mp4", first["url"])
}

// 反解链路的 camelCase 视频字段：inputReference 必须当**视频**接住，
// 且不得被当成「图片 + 视频混传」而误毙（hasAnyReferenceImage 要跳过它）。
func TestReverseAcceptsCamelCaseVideoField(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"jimeng-video-reverse","inputReference":"https://cdn.example/clip.mp4"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	inputs, ok := payload["inputs"].([]any)
	require.True(t, ok)
	require.Len(t, inputs, 1)
	first, ok := inputs[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, InputTypeVideo, first["type"])
	assert.Equal(t, "https://cdn.example/clip.mp4", first["url"])
}

// 反解的 prompt 可选（ArcReel 建单允许空 prompt），带 prompt 则当附加指令透传。
func TestReversePromptIsOptional(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"jimeng-video-reverse","input_reference":"https://cdn.example/c.mp4","prompt":"突出镜头运动"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	assert.Equal(t, "突出镜头运动", decodePayload(t, reader)["prompt"])
}

func TestReverseRejectsIllegalRequests(t *testing.T) {
	cases := []struct {
		name string
		body string
		code string
	}{
		{"missing video", `{"model":"jimeng-video-reverse"}`, "invalid_input_reference"},
		{"two videos", `{"model":"jimeng-video-reverse","videos":["https://a.example/1.mp4","https://a.example/2.mp4"]}`, "invalid_input_reference"},
		{"relative path video", `{"model":"jimeng-video-reverse","input_reference":"/tmp/clip.mp4"}`, "invalid_input_reference"},
		{"data uri video", `{"model":"jimeng-video-reverse","video":"data:video/mp4;base64,AAAA"}`, "invalid_input_reference"},
		{"ratio", `{"model":"jimeng-video-reverse","video":"https://a.example/1.mp4","ratio":"16:9"}`, "invalid_request"},
		{"seconds", `{"model":"jimeng-video-reverse","video":"https://a.example/1.mp4","seconds":10}`, "invalid_request"},
		{"images instead of video", `{"model":"jimeng-video-reverse","images":["https://a.example/1.png"]}`, "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, info, a := postVideoCtx(t, tc.body)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, tc.name)
			assert.Equal(t, tc.code, taskErr.Code)
		})
	}
}

// 反解传 multipart 文件直传时要给可读原因，而不是 JSON 语法错误。
func TestReverseRejectsMultipartUpload(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader("whatever"))
	c.Request.Header.Set("Content-Type", "multipart/form-data; boundary=xyz")

	info := fixedModelInfo()
	info.OriginModelName = ModelReverse
	a := &TaskAdaptor{}
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_input_reference", taskErr.Code)
}

// ── 结果收敛 ──

// ready 时的文本结果（视频反解）落入 TaskInfo.ResultText，不占用 Url。
func TestParseTaskResultSurfacesTextResult(t *testing.T) {
	a := &TaskAdaptor{}
	res, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"ready","sourceUrl":null,"resultPrompt":"一只猫在屋顶奔跑，逆光"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusSuccess, res.Status)
	assert.Equal(t, "一只猫在屋顶奔跑，逆光", res.ResultText)
	assert.Empty(t, res.Url)

	// result_prompt 兼容字段。
	alt, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"ready","result_prompt":"alt text"}`))
	require.NoError(t, err)
	assert.Equal(t, "alt text", alt.ResultText)

	// ready 但既无 URL 也无文本 → 失败（触发退款），不能算成功交付。
	empty, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"ready"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusFailure, empty.Status)
	assert.Equal(t, reasonEmptyResult, empty.Reason)
}

// ArcReel 托管产物是相对路径（需渠道密钥），不得当作可直交付 URL 透传出去。
func TestParseTaskResultHidesSelfHostedRelativeURL(t *testing.T) {
	a := &TaskAdaptor{}
	res, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"ready","sourceUrl":"/api/v1/remote-generation/jobs/job-1/outputs/output-a.png"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusSuccess, res.Status)
	assert.Empty(t, res.Url, "相对路径必须留给 content 代理，不能透传给客户端")

	// 公网 CDN 直链照旧透传（dola 既有行为不变）。
	direct, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"ready","sourceUrl":"https://v19-dola.dola.com/v/clip.mp4"}`))
	require.NoError(t, err)
	assert.Equal(t, "https://v19-dola.dola.com/v/clip.mp4", direct.Url)
}

// ⚠️ 2026-10-08 生产回归(langdu gemini-web-video): ArcReel/Worker 把 sourceUrl
// 拼成了**绝对** URL 上报, 旧逻辑只判 http 前缀就直传 → 客户端拿到的链接没有
// 渠道密钥, 401 打不开, content 代理同样透传后 502。自有托管路径无论相对还是
// 绝对都必须留给 content 代理回源。
func TestParseTaskResultHidesSelfHostedAbsoluteURL(t *testing.T) {
	a := &TaskAdaptor{}
	res, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"ready","sourceUrl":"https://arcreel.heibaidao.cn/api/v1/remote-generation/jobs/gen-abc/outputs/output-3f381fa.mp4"}`))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusSuccess, res.Status)
	assert.Empty(t, res.Url, "绝对形式的自有托管 URL 同样不能透传给客户端")

	// 判据本身: 路径形状识别, 与 host 无关
	assert.True(t, IsOwnedAssetPath("/api/v1/remote-generation/jobs/job-1/outputs/o.png"))
	assert.True(t, IsOwnedAssetPath("https://arcreel.heibaidao.cn/api/v1/remote-generation/jobs/gen-abc/outputs/o.mp4"))
	assert.True(t, IsOwnedAssetPath("http://localhost:8200/api/v1/remote-generation/jobs/job-1/outputs/o.png"))
	assert.False(t, IsOwnedAssetPath("https://v19-dola.dola.com/v/clip.mp4"))
	assert.False(t, IsOwnedAssetPath("https://arcreel.heibaidao.cn/api/v1/other/thing.png"))
	assert.False(t, IsOwnedAssetPath(""))
}

// ConvertToOpenAIVideo：文本结果进 metadata.prompt，图片/视频进 metadata.url + media_type。
func TestConvertToOpenAIVideoExposesResults(t *testing.T) {
	a := &TaskAdaptor{}

	textTask := &model.Task{
		TaskID:     "task_public001",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelReverse},
		Data:       []byte(`{"jobId":"job-1","status":"ready","resultPrompt":"镜头缓慢推近"}`),
	}
	raw, err := a.ConvertToOpenAIVideo(textTask)
	require.NoError(t, err)
	var ov map[string]any
	require.NoError(t, json.Unmarshal(raw, &ov))
	assert.Equal(t, "completed", ov["status"])
	metadata, ok := ov["metadata"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "镜头缓慢推近", metadata["prompt"])
	assert.Equal(t, "text", metadata["media_type"])

	videoTask := &model.Task{
		TaskID:     "task_public002",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelDola},
		Data:       []byte(`{"jobId":"job-2","status":"ready","sourceUrl":"https://v19-dola.dola.com/v/clip.mp4"}`),
	}
	rawVideo, err := a.ConvertToOpenAIVideo(videoTask)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(rawVideo, &ov))
	metadata = ov["metadata"].(map[string]any)
	assert.Equal(t, "https://v19-dola.dola.com/v/clip.mp4", metadata["url"])
	assert.Equal(t, "video", metadata["media_type"])

	imageTask := &model.Task{
		TaskID:     "task_public003",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelImage},
		Data:       []byte(`{"jobId":"job-3","status":"ready","sourceUrl":"/api/v1/remote-generation/jobs/job-3/outputs/o.png"}`),
	}
	rawImage, err := a.ConvertToOpenAIVideo(imageTask)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(rawImage, &ov))
	metadata = ov["metadata"].(map[string]any)
	// 相对路径 → 回落到 content 代理地址，客户端不会拿到打不开的链接。
	assert.Contains(t, metadata["url"], "/v1/videos/task_public003/content")
}

func decodePayload(t *testing.T, reader io.Reader) map[string]any {
	t.Helper()
	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	return payload
}

// 拒绝原因里必须带**模型名**而不是占位符，否则用户看到 "prompt is fixed-duration
// web Veo" 这种无法定位的错误。
func TestRejectionMessagesNameTheModel(t *testing.T) {
	cases := []struct {
		body       string
		wantSubstr string
	}{
		{`{"model":"gemini-web-video","prompt":"x","seconds":8}`, "gemini-web-video"},
		{`{"model":"Nano Banana Pro","prompt":"x","resolution":"2k"}`, "Nano Banana Pro"},
		{`{"model":"jimeng-video-reverse","video":"https://a.example/1.mp4","ratio":"16:9"}`, "jimeng-video-reverse"},
	}
	for _, tc := range cases {
		c, info, a := postVideoCtx(t, tc.body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, tc.body)
		assert.Contains(t, taskErr.Message, tc.wantSubstr, tc.body)
	}
}

// Veo 不下发 duration：官网没有时长控件，写进载荷只会让人误以为时长被执行了。
func TestVeoPayloadOmitsDuration(t *testing.T) {
	c, info, a := postVideoCtx(t, `{"model":"gemini-web-video","prompt":"x","ratio":"1:1"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	vp, ok := decodePayload(t, reader)["videoParams"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "1:1", vp["ratio"])
	_, hasDuration := vp["duration"]
	assert.False(t, hasDuration, "Veo 载荷不得含 duration")
}

// multipart 拒绝对四个模型都成立（ArcReel 只吃公网 URL），文案不能说成只讲反解。
func TestMultipartRejectionIsModelAgnostic(t *testing.T) {
	for _, model := range ModelList() {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader("whatever"))
		c.Request.Header.Set("Content-Type", "multipart/form-data; boundary=xyz")

		info := fixedModelInfo()
		info.OriginModelName = model
		a := &TaskAdaptor{}
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, model)
		assert.Equal(t, "invalid_input_reference", taskErr.Code, model)
		assert.Contains(t, taskErr.Message, "公网可访问", model)
		assert.NotContains(t, taskErr.Message, "视频反解暂不支持", model)
	}
}

// 反解的文本结果优先取落库的 PrivateData（权威副本），task.Data 缺字段也能返回。
func TestConvertToOpenAIVideoPrefersStoredResultText(t *testing.T) {
	a := &TaskAdaptor{}
	task := &model.Task{
		TaskID:     "task_text_only",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelReverse},
		PrivateData: model.TaskPrivateData{
			ResultText: "落库的权威提示词",
		},
		// 快照里没有 resultPrompt（模拟脱敏/字段丢失）
		Data: []byte(`{"jobId":"job-1","status":"ready"}`),
	}
	raw, err := a.ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	var ov map[string]any
	require.NoError(t, json.Unmarshal(raw, &ov))
	assert.Equal(t, "completed", ov["status"])
	metadata, ok := ov["metadata"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "落库的权威提示词", metadata["prompt"])
	// 文本交付物不得给 url（否则客户端会去拉不存在的媒体文件）。
	_, hasURL := metadata["url"]
	assert.False(t, hasURL, "文本任务不得带 metadata.url")
}

// ── doubao（豆包官网，独立于 dola 的执行站点）──

func TestDoubaoVideoRoutesToDoubaoPlatform(t *testing.T) {
	// 公开名 seedance-2-5，载荷里必须翻译成官网真名。
	c, info, a := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"海底世界","seconds":30}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, kindDoubaoVideo, req.Kind)

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	assert.Equal(t, "doubao", payload["platformId"])
	assert.Equal(t, OutputModeVideo, payload["outputMode"])
	vp, _ := payload["videoParams"].(map[string]any)
	require.NotNil(t, vp)
	assert.Equal(t, "doubao-seedance-2-5-flash-260628", vp["model"], "2026-12-17 起公开短名 seedance-2-5 必须翻译成 2.5 Flash 真名")
	assert.Equal(t, float64(30), vp["duration"], "豆包支持 30s 档（与 dola 2.0 的三档不同）")
}

// seedance-2-5（豆包官网）**不支持**音频参数：Worker 侧豆包注入器（src/platforms/doubao/）
// 没有任何音频/音轨开关，官网 UI 上那个能力我们不去驱动。
//
// 但「不支持」不等于「要报错」。第三方客户端常按别家习惯带 audio / generate_audio /
// with_audio 过来（老板 2026-10-25 明确：忽略就行）。这些键不在 clientRequest 里，
// encoding/json 解码时直接丢弃，所以天然不会 400 —— 本测试把这个契约钉住，
// 顺带断言它**不能漏进 videoParams**：ArcReel 对未知键要么 422、要么静默吞，
// 两种都会让「客户端以为要了音频、我们以为没要」变成一次说不清的争议。
func TestDoubaoIgnoresAudioFields(t *testing.T) {
	bodies := []string{
		`{"model":"seedance-2-5","prompt":"x","audio":true}`,
		`{"model":"seedance-2-5","prompt":"x","generate_audio":true}`,
		`{"model":"seedance-2-5","prompt":"x","with_audio":"yes","audio_format":"mp3"}`,
	}
	banned := []string{"audio", "generate_audio", "generateAudio", "with_audio", "audio_format"}
	for _, body := range bodies {
		c, info, a := postVideoCtx(t, body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), "音频字段必须被忽略而不是报错: %s", body)

		reader, err := a.BuildRequestBody(c, info)
		require.NoError(t, err, body)
		payload := decodePayload(t, reader)

		vp, _ := payload["videoParams"].(map[string]any)
		require.NotNil(t, vp, body)
		assert.Equal(t, "doubao-seedance-2-5-flash-260628", vp["model"], body)
		for _, key := range banned {
			_, inVideoParams := vp[key]
			assert.False(t, inVideoParams, "%s: videoParams 不应带 %s", body, key)
			_, atTop := payload[key]
			assert.False(t, atTop, "%s: 建单载荷顶层不应带 %s", body, key)
		}
	}
}

func TestDoubaoRatioNotInventedWhenUnspecified(t *testing.T) {
	// 豆包「未指定不编造」：公共段 resolveRatio 会把空值填成 16:9（dola 口径），
	// 豆包必须覆盖回空 —— Worker 端保持官网当前状态（出厂「自动」档）。
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0fast","prompt":"x"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, "", req.Ratio, "未指定比例时不得编造 16:9")

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	vp, _ := payload["videoParams"].(map[string]any)
	assert.Equal(t, "", vp["ratio"])

	// 缺省时长回落 5（与 Worker 侧 DOUBAO_DEFAULT_DURATION 一致）。
	assert.Equal(t, 5, req.Duration)
	// 2026-12-22 新口径：只卖 480p/720p，未指定时**显式下发 480p**
	// （留空会让官网自选高档，我们却只按 480p 收钱）。
	assert.Equal(t, "480p", req.Resolution, "未指定分辨率时固定 480p")
	assert.Equal(t, "480p", vp["resolution"])
}

func TestDoubao20FastAccepts15sAndRejectsOutOfRange(t *testing.T) {
	// 2026-11-09 用户口径：2.0 Fast 当时放开到 4–30 秒；2026-12-22 商品口径
	// 收窄到 **4–15 秒**（15 秒必须受理且原样透传，16 秒起在入口 400，不截断）。
	for _, field := range []string{"seconds", "duration"} {
		c, info, a := postVideoCtx(t, fmt.Sprintf(`{"model":"seedance-2.0fast","prompt":"x","%s":15}`, field))
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), field)
		req, err := getNormalizedRequest(c)
		require.NoError(t, err)
		assert.Equal(t, 15, req.Duration, "%s=15 必须原样透传", field)
	}
	for _, value := range []int{3, 16, 30} {
		c, info, a := postVideoCtx(t, fmt.Sprintf(`{"model":"seedance-2.0fast","prompt":"x","seconds":%d}`, value))
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, "seconds=%d 应被拒", value)
		assert.Equal(t, "invalid_duration", taskErr.Code, "seconds=%d", value)
	}
}

// dola（seedance-2.0）时长口径为 5–15 秒区间（2026-10-24 曾锁定 10 秒，
// 2026-10-26 按用户要求恢复为区间透传）：区间内任意整数秒原样透传、不吸附，
// 区间外一律 400；未指定 → 缺省 15。价格不变（按次计费，与时长无关）。
// ⚠️ 豆包 2.0 Fast 是 4–15 秒，与 dola **不再同口径**，见
// TestDoubao20FastAccepts15sAndRejectsOutOfRange。
func TestDolaDurationPassesThroughArbitraryValues(t *testing.T) {
	// 区间内任意整数秒原样透传（含非档位值 7）。
	for _, value := range []int{5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15} {
		for _, field := range []string{"seconds", "duration"} {
			c, info, a := postVideoCtx(t,
				fmt.Sprintf(`{"model":%q,"prompt":"hi","%s":%d}`, ModelDola, field, value))
			require.Nil(t, a.ValidateRequestAndSetAction(c, info),
				"dola %s=%d 应在区间内被受理", field, value)

			req, err := getNormalizedRequest(c)
			require.NoError(t, err)
			assert.Equal(t, value, req.Duration,
				"dola %s=%d 应原样透传（任意秒真跑，不吸附）", field, value)
		}
	}

	// 未指定时长 → 缺省 15（与上游兜底口径一致）。
	c, info, a := postVideoCtx(t, `{"model":"seedance-2.0","prompt":"hi"}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, 15, req.Duration, "dola 未指定时长应缺省 15 秒")

	// 区间外一律 400：下限以下、上限以上、以及 2.0 系没有的 30s 档。
	for _, value := range []int{4, 16, 30} {
		for _, field := range []string{"seconds", "duration"} {
			c, info, a := postVideoCtx(t,
				fmt.Sprintf(`{"model":%q,"prompt":"hi","%s":%d}`, ModelDola, field, value))
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, "dola %s=%d 应被拒", field, value)
			assert.Equal(t, "invalid_duration", taskErr.Code, "dola %s=%d", field, value)
		}
	}
}

func TestDoubao20FastDurationPassesThroughArbitraryValues(t *testing.T) {
	// 对外 4–15 区间内任意整数秒原样透传（含非档位值 7/13）。
	// 2026-12-22 由 4–30 收窄：官网仍能吃 16–30，但本商品不再卖。
	for value := 4; value <= 15; value++ {
		for _, field := range []string{"seconds", "duration"} {
			c, info, a := postVideoCtx(t,
				fmt.Sprintf(`{"model":%q,"prompt":"hi","%s":%d}`, ModelDoubao20Fast, field, value))
			require.Nil(t, a.ValidateRequestAndSetAction(c, info),
				"db %s=%d 应在区间内被受理", field, value)

			req, err := getNormalizedRequest(c)
			require.NoError(t, err)
			assert.Equal(t, value, req.Duration,
				"db %s=%d 应原样透传（任意秒真跑，不吸附）", field, value)
		}
	}

	// 区间外一律 400（3 与 16/31 越界，入口就挡，不回落默认、不截到 15）。
	for _, value := range []int{3, 16, 31} {
		c, info, a := postVideoCtx(t,
			fmt.Sprintf(`{"model":%q,"prompt":"hi","seconds":%d}`, ModelDoubao20Fast, value))
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, "db seconds=%d 应被拒", value)
		assert.Equal(t, "invalid_duration", taskErr.Code, "db seconds=%d", value)
	}
}

// 2026-12-17 用户口径：请求豆包 2.5 的模型全部切换为 2.5 Flash；
// Flash 时长口径 4–30 秒（2026-11-23 放宽），区间外显式 400。
func TestDoubao25DurationUsesFlashRange4To30(t *testing.T) {
	for _, value := range []int{4, 5, 7, 12, 23, 29, 30} {
		for _, field := range []string{"seconds", "duration"} {
			c, info, a := postVideoCtx(t,
				fmt.Sprintf(`{"model":"seedance-2-5","prompt":"hi","%s":%d}`, field, value))
			require.Nil(t, a.ValidateRequestAndSetAction(c, info),
				"2.5→2.5 Flash %s=%d 应被受理", field, value)

			req, err := getNormalizedRequest(c)
			require.NoError(t, err)
			assert.Equal(t, value, req.Duration, "2.5→2.5 Flash %s=%d 必须原样透传", field, value)
		}
	}

	// 区间外 / 非正数不是合法时长。
	for _, value := range []int{0, -1, 1, 3, 31, 99} {
		c, info, a := postVideoCtx(t,
			fmt.Sprintf(`{"model":"seedance-2-5","prompt":"hi","seconds":%d}`, value))
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, "2.5→2.5 Flash seconds=%d 应被拒", value)
		assert.Equal(t, "invalid_duration", taskErr.Code, "2.5→2.5 Flash seconds=%d", value)
	}
}

// 2026-10-12 计价口径分家；2026-12-22 改价并分档：
//   - seedance-2.0fast 按秒 + 分辨率分档：480p ¥0.11 / 720p ¥0.18 元每秒
//     （ModelPrice 只存 480p 基准，720p 由 size 倍率乘回）；
//   - seedance-2-5 按次（¥3.50/次）。
//
// EstimateBilling 必须如实给出 seconds + size：漏 seconds 会**静默按 1 秒收费**，
// 漏 size 会让 720p 按 480p 的价卖（每单少收 0.07 元/秒）。
func TestDoubaoBillingModeIsPerSecondForFastAndPerCallFor25(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     string
		wantSecs float64
		wantSize float64
	}{
		{"5 秒 480p 默认", `{"model":"seedance-2.0fast","prompt":"x","duration":5}`, 5, 1},
		{"9 秒非档位值", `{"model":"seedance-2.0fast","prompt":"x","duration":9}`, 9, 1},
		{"缺省 5 秒", `{"model":"seedance-2.0fast","prompt":"x"}`, 5, 1},
		{"15 秒上限", `{"model":"seedance-2.0fast","prompt":"x","duration":15}`, 15, 1},
		{"11 秒非档位值", `{"model":"seedance-2.0fast","prompt":"x","duration":11}`, 11, 1},
		{"5 秒 720p", `{"model":"seedance-2.0fast","prompt":"x","duration":5,"resolution":"720p"}`, 5, 0.18 / 0.11},
		{"5 秒 720P 大写", `{"model":"seedance-2.0fast","prompt":"x","duration":5,"resolution":"720P"}`, 5, 0.18 / 0.11},
	} {
		c, info, a := postVideoCtx(t, tc.body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), tc.name)
		billing := a.EstimateBilling(c, info)
		require.NotNil(t, billing, tc.name)
		assert.InDelta(t, tc.wantSecs, billing["seconds"], 1e-9, tc.name)
		assert.InDelta(t, tc.wantSize, billing["size"], 1e-9, tc.name)
	}

	// 按次模型不得注入任何倍率（否则 relay_task.go 会把按次价再乘一遍）。
	for _, body := range []string{
		`{"model":"seedance-2-5","prompt":"x","duration":30}`,
		`{"model":"seedance-2-5","prompt":"x","duration":5}`,
	} {
		c, info, a := postVideoCtx(t, body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), body)
		assert.Nil(t, a.EstimateBilling(c, info), body)
	}
}

// 豆包 2.0 Mini（sd-seedance-2.0mini，2026-12-19 上架）：4–15 秒任意整数秒、
// 分辨率 480p/720p 可选（1080P 显式拒绝）、按秒计费给 seconds 倍率。
func TestDoubao20MiniDurationResolutionAndBilling(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"4 秒下限", `{"model":"sd-seedance-2.0mini","prompt":"x","seconds":4}`},
		{"15 秒上限", `{"model":"sd-seedance-2.0mini","prompt":"x","duration":15}`},
		{"非档位值 9", `{"model":"sd-seedance-2.0mini","prompt":"x","seconds":9}`},
	} {
		c, info, a := postVideoCtx(t, tc.body)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), tc.name)
		req, err := getNormalizedRequest(c)
		require.NoError(t, err)
		assert.Equal(t, map[string]float64{"seconds": float64(req.Duration)}, a.EstimateBilling(c, info), tc.name)
	}
	for _, tc := range []struct {
		name string
		body string
		code string
	}{
		{"3 秒越界", `{"model":"sd-seedance-2.0mini","prompt":"x","seconds":3}`, "invalid_duration"},
		{"16 秒越界", `{"model":"sd-seedance-2.0mini","prompt":"x","seconds":16}`, "invalid_duration"},
		{"1080P 拒", `{"model":"sd-seedance-2.0mini","prompt":"x","seconds":5,"resolution":"1080P"}`, "invalid_request"},
	} {
		c, info, a := postVideoCtx(t, tc.body)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, tc.name)
		assert.Equal(t, tc.code, taskErr.Code, tc.name)
	}
	// 480p / 720p 是合法档（与 2.0 标准版的固定 720p 不同）。
	for _, raw := range []string{"480P", "720P"} {
		c, info, a := postVideoCtx(t, `{"model":"sd-seedance-2.0mini","prompt":"x","seconds":5,"resolution":"`+raw+`"}`)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), raw)
	}
}

func TestDoubaoAcceptsAutoRatioAndRejectsIllegal(t *testing.T) {
	// auto 是豆包官网出厂档，必须接受。
	c, info, a := postVideoCtx(t, `{"model":"seedance-2-5","prompt":"x","ratio":"auto","seconds":10}`)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, "auto", req.Ratio)

	cases := []struct {
		name string
		body string
		code string
	}{
		{"bad ratio", `{"model":"seedance-2-5","prompt":"x","ratio":"4:2"}`, "invalid_ratio"},
		{"bad seconds", `{"model":"seedance-2-5","prompt":"x","seconds":0}`, "invalid_duration"},
		{"bad duration", `{"model":"seedance-2-5","prompt":"x","duration":-1}`, "invalid_duration"},
		{"unsupported resolution", `{"model":"seedance-2-5","prompt":"x","resolution":"4K"}`, "invalid_request"},
		{"unknown model", `{"model":"doubao-seedance-2-0-260128","prompt":"x"}`, "invalid_model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			badCtx, badInfo, badAdaptor := postVideoCtx(t, tc.body)
			taskErr := badAdaptor.ValidateRequestAndSetAction(badCtx, badInfo)
			require.NotNil(t, taskErr)
			assert.Equal(t, tc.code, taskErr.Code)
		})
	}
}

// ============================
// 万相 wan2.7 免灵感值（图生 / 编辑，2026-10-16 上架）
// ============================

// SpecFor 必须把两个公开模型都路由到 tongyiwan 平台；未知模型不回落 dola。
func TestSpecForRoutesEveryWanModel(t *testing.T) {
	spec, ok := SpecFor(ModelWan27I2V)
	require.True(t, ok)
	assert.Equal(t, PlatformIDTongyiwan, spec.PlatformID)
	assert.Equal(t, OutputModeVideo, spec.OutputMode)
	assert.Equal(t, kindWanI2VVideo, spec.Kind)

	spec, ok = SpecFor(ModelWan27Edit)
	require.True(t, ok)
	assert.Equal(t, PlatformIDTongyiwan, spec.PlatformID)
	assert.Equal(t, OutputModeVideo, spec.OutputMode)
	assert.Equal(t, kindWanEditVideo, spec.Kind)

	// 上游 wan 系真名（dashscope/官网口径）不得被本渠道接受：那本该走 custom-provider。
	_, ok = SpecFor("wan2.7-t2v")
	assert.False(t, ok)
	_, ok = SpecFor("wan3.0")
	assert.False(t, ok)
}

// 图生路线：prompt 必填；缺省时长 5、无分辨率；参考图 ≤2；不收参考视频。
func TestWanI2VValidateAcceptsMinimalAndLimitsReferences(t *testing.T) {
	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"一只熊猫在竹林里散步"}`, ModelWan27I2V))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, kindWanI2VVideo, req.Kind)
	assert.Equal(t, wanDefaultDuration, req.Duration)
	assert.Empty(t, req.Resolution)
	assert.Empty(t, req.Videos)

	// 2 张参考图是上限，合法。
	c, info, a = postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"p","seconds":10,"resolution":"1080P","images":["https://a.example/1.png","https://a.example/2.png"]}`,
		ModelWan27I2V))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err = getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, 10, req.Duration)
	assert.Equal(t, "1080P", req.Resolution)
	assert.Len(t, req.Images, 2)
}

// 图生路线越界一律 400，且**不产生建单**（由 ValidateRequestAndSetAction 提前拦截）。
func TestWanI2VRejectsIllegalRequests(t *testing.T) {
	cases := map[string]struct {
		body string
		code string
	}{
		"prompt is required": {fmt.Sprintf(`{"model":%q}`, ModelWan27I2V), "invalid_request"},
		"duration too long":  {fmt.Sprintf(`{"model":%q,"prompt":"p","seconds":30}`, ModelWan27I2V), "invalid_duration"},
		"duration too short": {fmt.Sprintf(`{"model":%q,"prompt":"p","duration":2}`, ModelWan27I2V), "invalid_duration"},
		"resolution illegal": {fmt.Sprintf(`{"model":%q,"prompt":"p","resolution":"480P"}`, ModelWan27I2V), "invalid_resolution"},
		"too many images": {fmt.Sprintf(`{"model":%q,"prompt":"p","images":["https://a.example/1.png","https://a.example/2.png","https://a.example/3.png"]}`,
			ModelWan27I2V), "invalid_input_reference"},
		"no reference video":     {fmt.Sprintf(`{"model":%q,"prompt":"p","videos":["https://a.example/clip.mp4"]}`, ModelWan27I2V), "invalid_input_reference"},
		"n is meaningless":       {fmt.Sprintf(`{"model":%q,"prompt":"p","n":2}`, ModelWan27I2V), "invalid_request"},
		"image url must be http": {fmt.Sprintf(`{"model":%q,"prompt":"p","images":["data:image/png;base64,AAAA"]}`, ModelWan27I2V), "invalid_input_reference"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, info, a := postVideoCtx(t, tc.body)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, name)
			assert.Equal(t, tc.code, taskErr.Code, name)
			assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, name)
		})
	}
}

// 图生路线建单载荷：platformId=tongyiwan、model=Wan2_7、generationMode 为空、
// inputs 全是 reference_image。
func TestWanI2VBuildsTongyiwanPayload(t *testing.T) {
	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"海边日落","duration":5,"resolution":"720P","ratio":"16:9","images":["https://a.example/1.png"]}`,
		ModelWan27I2V))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	assert.Equal(t, PlatformIDTongyiwan, payload["platformId"])
	assert.Equal(t, OutputModeVideo, payload["outputMode"])
	vp, _ := payload["videoParams"].(map[string]any)
	require.NotNil(t, vp)
	assert.Equal(t, wanUpstreamModel, vp["model"])
	assert.Equal(t, float64(5), vp["duration"])
	assert.Equal(t, "720P", vp["resolution"])
	assert.Equal(t, "16:9", vp["ratio"])
	assert.NotContains(t, vp, "generationMode", "图生路线不得带 generationMode")

	inputs, _ := payload["inputs"].([]any)
	require.Len(t, inputs, 1)
	first, _ := inputs[0].(map[string]any)
	assert.Equal(t, InputTypeImage, first["type"])
}

// 编辑路线：主视频必须恰 1 个，走 reference_video 槽；payload 带 generationMode='edit'。
func TestWanEditRequiresOneVideoAndBuildsEditPayload(t *testing.T) {
	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"把背景换成雪山","videos":["https://a.example/clip.mp4"],"images":["https://a.example/ref.png"]}`,
		ModelWan27Edit))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))

	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, kindWanEditVideo, req.Kind)
	assert.Len(t, req.Videos, 1)

	reader, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	payload := decodePayload(t, reader)
	vp, _ := payload["videoParams"].(map[string]any)
	require.NotNil(t, vp)
	assert.Equal(t, "edit", vp["generationMode"], "编辑路线必须显式带 generationMode，让 job 记录自解释")
	assert.Equal(t, wanUpstreamModel, vp["model"])

	inputs, _ := payload["inputs"].([]any)
	require.Len(t, inputs, 2, "主视频 + 1 张参考图")
	first, _ := inputs[0].(map[string]any)
	assert.Equal(t, InputTypeVideo, first["type"], "主视频必须排在最前并走 reference_video 槽")
	second, _ := inputs[1].(map[string]any)
	assert.Equal(t, InputTypeImage, second["type"])
}

// 编辑路线：素材数量不合法一律 400。
func TestWanEditRejectsIllegalRequests(t *testing.T) {
	cases := map[string]struct {
		body string
		code string
	}{
		"no video": {fmt.Sprintf(`{"model":%q,"prompt":"p"}`, ModelWan27Edit), "invalid_input_reference"},
		"two videos": {fmt.Sprintf(`{"model":%q,"prompt":"p","videos":["https://a.example/a.mp4","https://a.example/b.mp4"]}`,
			ModelWan27Edit), "invalid_input_reference"},
		"too many images": {fmt.Sprintf(`{"model":%q,"prompt":"p","videos":["https://a.example/a.mp4"],"images":["https://a.example/1.png","https://a.example/2.png","https://a.example/3.png","https://a.example/4.png","https://a.example/5.png","https://a.example/6.png","https://a.example/7.png","https://a.example/8.png","https://a.example/9.png","https://a.example/10.png","https://a.example/11.png"]}`,
			ModelWan27Edit), "invalid_input_reference"},
		"video url must be http": {fmt.Sprintf(`{"model":%q,"prompt":"p","videos":["/tmp/clip.mp4"]}`, ModelWan27Edit), "invalid_input_reference"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, info, a := postVideoCtx(t, tc.body)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, name)
			assert.Equal(t, tc.code, taskErr.Code, name)
			assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, name)
		})
	}
}

// 万相两个模型都是**按次**计费：EstimateBilling 必须返回 nil。
// 否则 relay_task.go 会把按次价再乘一遍倍率（¥0.3/次 × 15 秒 = ¥4.5，账实不符）。
func TestWanBillingIsPerCall(t *testing.T) {
	for _, modelName := range []string{ModelWan27I2V, ModelWan27Edit} {
		t.Run(modelName, func(t *testing.T) {
			body := fmt.Sprintf(`{"model":%q,"prompt":"p","seconds":10}`, modelName)
			if modelName == ModelWan27Edit {
				body = fmt.Sprintf(`{"model":%q,"prompt":"p","seconds":10,"videos":["https://a.example/clip.mp4"]}`, modelName)
			}
			c, info, a := postVideoCtx(t, body)
			require.Nil(t, a.ValidateRequestAndSetAction(c, info))
			assert.Nil(t, a.EstimateBilling(c, info), "按次模型不得返回倍率")
		})
	}
}

// 直接上传（multipart）对万相同样必须拒绝：ArcReel 只收公网 URL 素材。
func TestWanRejectsMultipartUpload(t *testing.T) {
	for _, modelName := range []string{ModelWan27I2V, ModelWan27Edit} {
		t.Run(modelName, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader("--x--"))
			c.Request.Header.Set("Content-Type", "multipart/form-data; boundary=x")
			info := fixedModelInfo()
			a := &TaskAdaptor{}
			a.Init(info)
			taskErr := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, taskErr, modelName)
			assert.Equal(t, "invalid_input_reference", taskErr.Code)
		})
	}
}

// 2026-10-18 用户拍板：失败原因对内/对外拆分。
//
// 背景：旧链路把 Worker 的内部诊断串（含 free-mode-guard / params-ok 这类内部符号）
// 原样塞进 OpenAIVideoError.Message 返回给终端客户。客户看到的是
// `提交重试耗尽(free_mode_not_ready): free-mode-guard: 提交将消耗灵感值（cost:unknown）…`
// —— 既有内部符号，判断本身还是错的。
//
// 现在 ArcReel 把 `error`（对外，官网拒绝类 = 官网原话原样）与
// `errorDiagnostic`（内部原文）分开返回，这里守三件事：
//  1. 客户只拿到对外文案；
//  2. 内部诊断**不出现在响应体任何位置**；
//  3. 上游没给原因时兜底是中性文案，不再谎报「内容审核不通过」。
func TestConvertToOpenAIVideoKeepsDiagnosticsOutOfResponse(t *testing.T) {
	a := &TaskAdaptor{}

	task := &model.Task{
		TaskID:     "task_public_fail",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelDola},
		Data: []byte(`{"jobId":"gen-1","status":"failed",` +
			`"error":"抱歉，由于模型可能带来准确性问题，我无法为你生成相应内容。",` +
			`"errorCode":"content_rejected",` +
			`"errorDiagnostic":"提交重试耗尽(free_mode_not_ready): free-mode-guard: 提交将消耗灵感值（cost:unknown），远端任务拒绝扣费提交"}`),
	}
	raw, err := a.ConvertToOpenAIVideo(task)
	require.NoError(t, err)

	// 整段响应里都不得出现内部符号——不只 error.message，防止将来挪到别的字段。
	body := string(raw)
	for _, internal := range []string{"free-mode-guard", "free_mode_not_ready", "cost:unknown", "params-ok", "提交重试耗尽"} {
		assert.NotContains(t, body, internal, "内部诊断不得出现在客户响应里")
	}

	var ov map[string]any
	require.NoError(t, json.Unmarshal(raw, &ov))
	assert.Equal(t, "failed", ov["status"])
	errObj, ok := ov["error"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "failed", errObj["code"])
	// 官网原话原样回传（用户明确要求）。
	assert.Equal(t, "抱歉，由于模型可能带来准确性问题，我无法为你生成相应内容。", errObj["message"])
}

// 手动取消填了失败说明 → OpenAI video 查询响应把这句原样交给客户；
// 没填说明时行为零变化，仍是「任务已取消」（2026-11-13）。
func TestConvertToOpenAIVideoCancelledSurfacesAdminReason(t *testing.T) {
	a := &TaskAdaptor{}

	task := &model.Task{
		TaskID:     "task_cancel_with_reason",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelDola},
		Data:       []byte(`{"jobId":"gen-1","status":"cancelled","error":"素材涉及版权，无法生成"}`),
	}
	raw, err := a.ConvertToOpenAIVideo(task)
	require.NoError(t, err)

	var ov map[string]any
	require.NoError(t, json.Unmarshal(raw, &ov))
	assert.Equal(t, "failed", ov["status"])
	errObj, ok := ov["error"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "cancelled", errObj["code"])
	assert.Equal(t, "素材涉及版权，无法生成", errObj["message"])

	// 默认零变化：上游没给说明时仍是「任务已取消」。
	noReasonTask := &model.Task{
		TaskID:     "task_cancel_no_reason",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelDola},
		Data:       []byte(`{"jobId":"gen-2","status":"cancelled"}`),
	}
	rawNoReason, err := a.ConvertToOpenAIVideo(noReasonTask)
	require.NoError(t, err)
	var ovNoReason map[string]any
	require.NoError(t, json.Unmarshal(rawNoReason, &ovNoReason))
	assert.Equal(t, reasonCancelled, ovNoReason["error"].(map[string]any)["message"])
}

// 上游没给原因时，兜底必须是中性文案：不能再用「内容审核不通过」谎报归因
// （那会让客户拿着错误方向去改提示词）。
func TestParseTaskResultFailureFallbackIsNeutral(t *testing.T) {
	a := &TaskAdaptor{}

	noReason, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"failed"}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusFailure, noReason.Status)
	assert.Equal(t, reasonUnknownFailure, noReason.Reason)
	assert.NotEqual(t, taskcommon.ReasonContentModeration, noReason.Reason)

	// ConvertToOpenAIVideo 走的是 task.Data 快照，同一口径。
	task := &model.Task{
		TaskID:     "task_public_noreason",
		Progress:   "100%",
		Properties: model.Properties{OriginModelName: ModelDola},
		Data:       []byte(`{"jobId":"job-1","status":"failed"}`),
	}
	raw, err := a.ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	var ov map[string]any
	require.NoError(t, json.Unmarshal(raw, &ov))
	errObj := ov["error"].(map[string]any)
	assert.Equal(t, reasonUnknownFailure, errObj["message"])
	assert.NotContains(t, errObj["message"], "内容审核")
}

// 官网拒绝类必须原样回传官网原话（哪怕它含「不支持」「额度」等会被规则改写的词），
// 且 errorCode 要能区分「换号有用（quota）」与「换号无用（content）」。
func TestParseTaskResultPassesThroughOfficialQuote(t *testing.T) {
	a := &TaskAdaptor{}

	refusal := "抱歉，由于模型可能带来准确性问题，我无法为你生成相应内容。你可以尝试提出其他需求。"
	res, err := a.ParseTaskResult([]byte(`{"jobId":"job-1","status":"failed","error":` + strconv.Quote(refusal) + `,"errorCode":"content_rejected"}`))
	require.NoError(t, err)
	assert.Equal(t, refusal, res.Reason)

	paywall := "这是专业版 Dola Plus 专属能力，开通 Dola Plus，我就能继续为你服务。"
	res2, err := a.ParseTaskResult([]byte(`{"jobId":"job-2","status":"failed","error":` + strconv.Quote(paywall) + `,"errorCode":"quota_exhausted"}`))
	require.NoError(t, err)
	assert.Equal(t, paywall, res2.Reason)
}

// ---------------------------------------------------------------------------
// 参考视频时长闸门（2026-10-31 老板要求：所有支持视频参考的模型 ≤15 秒）
// ---------------------------------------------------------------------------

// refVideoTestMP4 拼出 ftyp + moov(mvhd) 的最小可解析结构，用来给探测端喂真实时长。
func refVideoTestMP4(t *testing.T, seconds float64) []byte {
	t.Helper()
	payload := []byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 2}
	var ts [4]byte
	binary.BigEndian.PutUint32(ts[:], 1000)
	payload = append(payload, ts[:]...)
	var d [4]byte
	binary.BigEndian.PutUint32(d[:], uint32(seconds*1000))
	payload = append(payload, d[:]...)
	tail := make([]byte, 80)
	binary.BigEndian.PutUint32(tail[0:4], 0x00010000)
	binary.BigEndian.PutUint32(tail[76:80], 1)
	payload = append(payload, tail...)

	box := func(kind string, body []byte) []byte {
		out := make([]byte, 8, 8+len(body))
		binary.BigEndian.PutUint32(out[0:4], uint32(8+len(body)))
		copy(out[4:8], kind)
		return append(out, body...)
	}
	out := box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2"))
	return append(out, box("moov", box("mvhd", payload))...)
}

// serveRefVideo 起一个只吐这段 MP4 的本地服务器，并关掉 SSRF 保护让 127.0.0.1 能过。
func serveRefVideo(t *testing.T, seconds float64) string {
	t.Helper()
	fetch := system_setting.GetFetchSetting()
	orig := *fetch
	fetch.EnableSSRFProtection = false
	t.Cleanup(func() { *fetch = orig })

	body := refVideoTestMP4(t, seconds)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/clip.mp4"
}

// 编辑链路的主视频必须 ≤15 秒：输出时长「跟随主视频」，超长素材上游要么拒、
// 要么按超长时长跑，成本与报价脱节。本地 400 不扣费、不 AutoBan。
func TestWanEditRejectsReferenceVideoOver15s(t *testing.T) {
	url := serveRefVideo(t, 20)

	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"把背景换成雪山","videos":[%q]}`, ModelWan27Edit, url))
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr, "20 秒主视频必须本地拒绝")
	assert.Equal(t, "invalid_input_reference", taskErr.Code)
	assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
	assert.True(t, taskErr.LocalError, "必须是本地错误：不扣费、不触发渠道 AutoBan")
	assert.Contains(t, taskErr.Message, "15")
}

// 15 秒整必须放行：官方区间是闭区间，不能误伤。
func TestWanEditAllowsReferenceVideoExactly15s(t *testing.T) {
	url := serveRefVideo(t, 15)

	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"把背景换成雪山","videos":[%q]}`, ModelWan27Edit, url))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
}

// 视频反解是「从长视频里提取提示词」，长素材是正当输入 ——
// 给它套 15 秒限制会直接废掉这个能力，所以闸门刻意只装在编辑链路上。
func TestVideoReverseIsNotSubjectToRefVideoDurationLimit(t *testing.T) {
	url := serveRefVideo(t, 20)

	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"input_reference":[%q]}`, ModelReverse, url))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info),
		"反解链路不得受 15 秒闸门约束")
}

// 素材被拒时，错误信息里不能出现 base64 图片的字节流。
//
// 2026-11-01 实测发现：assertHTTPURL 用 %q 原样回显素材，
// 客户端传 base64 时整张图片的字节流被写进了 400 响应体与网关日志 ——
// 日志里等于落了一份用户的图片原文件。
func TestReferenceRejectionDoesNotLeakDataURLPayload(t *testing.T) {
	payload := strings.Repeat("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVowMTIzNDU2", 60)
	body := fmt.Sprintf(`{"model":%q,"prompt":"x","input_reference":["data:image/png;base64,%s"]}`,
		ModelWan27I2V, payload)

	c, info, a := postVideoCtx(t, body)
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)

	assert.NotContains(t, taskErr.Message, payload, "错误信息泄露了 base64 图片内容")
	assert.NotContains(t, taskErr.Message, "QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVowMTIzNDU2",
		"错误信息泄露了 base64 图片内容")
	assert.Contains(t, taskErr.Message, "data:image/png",
		"错误信息仍应指出素材是 data URL，方便客户定位")
}

// ── Seedance 2.5 Flash（2026-11-22 上架）──
//
// 用户口径：「再加一个 2.5 flash 的模型，机制和 2.0 一样（一个账号可以跑两条），
// 同样要上架 newapi」；2026-11-23 追加口径：「价格改为 4 元/条、支持 4-30 秒」。
// 这里锁死三件最容易回归的事：
//  1. 与 2.5 本体（任意正整数秒）不是同一套时长口径 → **4–30 秒**；
//  2. 固定 720p，显式传别的分辨率 400（不静默改规格交付）；
//  3. 计费是**按条一口价**：EstimateBilling 必须返回 nil（给了 seconds 就是
//     ¥4.0 × N，30 秒的片子收 ¥120）。
func TestDoubao25FlashParams(t *testing.T) {
	spec, ok := SpecFor(ModelDoubao25Flash)
	require.True(t, ok, "seedance-2-5-flash 必须在路由表里")
	assert.Equal(t, PlatformIDDoubao, spec.PlatformID)
	assert.Equal(t, OutputModeVideo, spec.OutputMode)
	assert.Equal(t, kindDoubaoVideo, spec.Kind)
	assert.Equal(t, doubaoUpstreamModel25Flash, spec.UpstreamModel)
	assert.Equal(t, "doubao-seedance-2-5-flash-260628", spec.UpstreamModel)

	// 4–30 秒：区间内任意整数透传
	for _, d := range []int{4, 5, 7, 15, 16, 29, 30} {
		c, info, a := postVideoCtx(t, fmt.Sprintf(
			`{"model":%q,"prompt":"x","duration":%d,"resolution":"720p"}`, ModelDoubao25Flash, d))
		require.Nil(t, a.ValidateRequestAndSetAction(c, info), "duration=%d 应当合法", d)
		req, err := getNormalizedRequest(c)
		require.NoError(t, err)
		assert.Equal(t, d, req.Duration)
		assert.Equal(t, "720p", req.Resolution)
	}

	// 区间外：显式 400，绝不静默成了 5 秒 / 30 秒
	for _, d := range []int{1, 3, 31, 99} {
		c, info, a := postVideoCtx(t, fmt.Sprintf(
			`{"model":%q,"prompt":"x","duration":%d}`, ModelDoubao25Flash, d))
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, "duration=%d 必须被拒", d)
		assert.Equal(t, "invalid_duration", taskErr.Code)
	}

	// 分辨率：缺省补唯一规格 720p；显式 480p/1080p 一律 400
	c, info, a := postVideoCtx(t, fmt.Sprintf(`{"model":%q,"prompt":"x","duration":5}`, ModelDoubao25Flash))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Equal(t, "720p", req.Resolution, "未指定分辨率应补该档唯一规格 720p")

	for _, res := range []string{"480p", "1080p"} {
		c, info, a := postVideoCtx(t, fmt.Sprintf(
			`{"model":%q,"prompt":"x","duration":5,"resolution":%q}`, ModelDoubao25Flash, res))
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, "resolution=%s 必须被拒", res)
		assert.Equal(t, "invalid_resolution", taskErr.Code, res)
	}

	// 计费：按条一口价 → EstimateBilling 必须返回 nil（30 秒也不乘倍率）
	for _, d := range []int{4, 15, 30} {
		c, info, a = postVideoCtx(t, fmt.Sprintf(
			`{"model":%q,"prompt":"x","duration":%d,"resolution":"720p"}`, ModelDoubao25Flash, d))
		require.Nil(t, a.ValidateRequestAndSetAction(c, info))
		assert.Nil(t, a.EstimateBilling(c, info),
			"duration=%d：按条 ¥4.0 必须不乘秒数倍率（给了 seconds 就是 ¥4.0 × %d）", d, d)
	}
}

// ElevenLabs 的参考视频口径（2026-11-23 真机标定）。
//
// 用户要求把这套限制**写在 new-api 这边**：渠道注释在 kindElevenlabsVideo 分支，
// 这里用测试把「能查的」钉死，并防止有人把像素门槛注释改飘。
//
// 上游像素门槛（报错原文）：
//
//	Pixel count must be between 407696 and 8847360. Please adjust your input and try again.
//
// ⇒ 480×480=230,400、360p 这类小视频一律被拒；Worker 注入的黑场必须是 1280×720
// （921,600）而不能是 480×480 —— 这条踩过。
func TestElevenlabsReferenceVideoConstraints(t *testing.T) {
	// 1) 像素门槛常量与上游口径一致（gw 不校验，只作为文档/测试锚点）
	assert.Equal(t, 407696, elevenlabsRefVideoMinPixels)
	assert.Equal(t, 8847360, elevenlabsRefVideoMaxPixels)
	assert.Less(t, 480*480, elevenlabsRefVideoMinPixels, "480x480 必须落在门槛之外（真机被拒过）")
	assert.GreaterOrEqual(t, 1280*720, elevenlabsRefVideoMinPixels, "Worker 黑场 1280x720 必须合法")

	// 2) 档位能力：Seedance 系收参考视频/音频，Gemini 档不收
	for _, m := range []string{ModelElevenlabs25, ModelElevenlabs20Mini} {
		assert.True(t, supportsElevenlabsAvRefs(m), "%s 应当支持参考视频", m)
	}
	assert.False(t, supportsElevenlabsAvRefs(ModelElevenlabsGemini), "Gemini 档只收参考图")

	// 3) Gemini 档带参考视频 → 网关直接 400（不静默丢掉客户的素材）
	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"x","duration":5,"media":[{"type":"reference_video","url":"https://example.com/v.mp4"}]}`,
		ModelElevenlabsGemini))
	taskErr := a.ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_input_reference", taskErr.Code)

	// 4) Seedance 档带参考视频 → 放行，且真的进了 inputs（不能只校验不落地）
	c, info, a = postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"x","duration":5,"media":[{"type":"reference_video","url":"https://example.com/v.mp4"}]}`,
		ModelElevenlabs25))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	req, err := getNormalizedRequest(c)
	require.NoError(t, err)
	assert.Len(t, req.Videos, 1)
}

// el-seedance-2.5（公开名）必须翻译成上游 `el-seedance-2.5flash`（2.5 Flash）。
//
// 三个事实叠在一起才看得出这个翻译不能省：
//  1. 公开名 2026-11-22 去掉了 flash 后缀，卖的是 Flash 档；
//  2. ArcReel 的别名表只收 `el-seedance-2.5flash`，透传 `el-seedance-2.5` 会 **400**；
//  3. 就算 ArcReel 放行，Worker 的归一表里 `el-seedance-2.5` = **2.5 本体**
//     （bytedance-seedance-v2.5，官网 5 倍消耗）→ 串档，成本比 Flash 高约 53%。
func TestElevenlabs25PublicNameMapsToFlashUpstream(t *testing.T) {
	spec, ok := SpecFor(ModelElevenlabs25)
	require.True(t, ok)
	assert.Equal(t, "el-seedance-2.5flash", spec.UpstreamModel,
		"公开名必须是商品名，真正执行的档位由 UpstreamModel 指定")

	c, info, a := postVideoCtx(t, fmt.Sprintf(
		`{"model":%q,"prompt":"x","duration":5,"resolution":"720p"}`, ModelElevenlabs25))
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	body, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	raw, err := io.ReadAll(body)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"model":"el-seedance-2.5flash"`)
	assert.NotContains(t, string(raw), `"model":"el-seedance-2.5"`)

	// mini 不翻译：公开名与上游名一致
	mini, _ := SpecFor(ModelElevenlabs20Mini)
	assert.Equal(t, "", mini.UpstreamModel)
}
