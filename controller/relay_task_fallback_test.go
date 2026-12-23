package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 2026-12-20 用户口径：2.5 特惠改派到 z-seedance-2.6 的请求失败后，
// 再重新发一次到 seedance-2.6-m3 提高成功率。
//
// 这一组测试盯住 4 个不能错的口径：
//  1. 只兜底「条件路由改派到 z-seedance-2.6」的请求（直连不兜底，避免计费口径漂移）；
//  2. 上游报错即未受理，4xx / 5xx 都兜底；只有 408/425/429/499/504/524 不重提（防重复扣费/不绕限流）；
//  3. 兜底请求体按 m3 的入参口径归一（resolution 小写、model 换成 seedance-2.6-m3，其余素材/比例/时长原样带过去）；
//  4. 兜底后计费仍按源模型 2.5 特惠口径（秒数含参考视频秒数、size 1.0），不按 m3 单价算。

func newFallbackTestCtx(t *testing.T, rawBody string) (*gin.Context, *relaycommon.RelayInfo, *service.RetryParam) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(rawBody))
	c.Request.Header.Set("Content-Type", "application/json")
	_, err := common.GetBodyStorage(c)
	require.NoError(t, err)

	info := &relaycommon.RelayInfo{
		OriginModelName:  "z-seedance-2.6",
		RouteOriginModel: "seedance2.5-特惠",
		ChannelMeta:      &relaycommon.ChannelMeta{},
		PriceData: types.PriceData{
			Quota: 205470,
			OtherRatios: map[string]float64{
				"seconds": 15, // 10 秒输出 + 5 秒参考视频（源 2.5 特惠口径）
				"size":    1.0,
			},
		},
	}
	retryParam := &service.RetryParam{
		Ctx:       c,
		ModelName: info.OriginModelName,
		Retry:     common.GetPointer(0),
	}
	return c, info, retryParam
}

func TestTaskSubmitFallbackTarget(t *testing.T) {
	target, ok := taskSubmitFallbackTarget("z-seedance-2.6", "seedance2.5-特惠")
	require.True(t, ok)
	assert.Equal(t, "seedance-2.6-m3", target)
	assert.NotContains(t, strings.ToLower(target), "flash", "兜底目标公开名不能带 flash")

	_, ok = taskSubmitFallbackTarget("z-seedance-2.6", "")
	assert.False(t, ok, "直连 z-seedance-2.6 不走兜底：m3 是另一套单价，会把对客价打歪")

	_, ok = taskSubmitFallbackTarget("seedance-2.6-m3", "seedance2.5-特惠")
	assert.False(t, ok, "只从 z-seedance-2.6 兜底一次，不能套娃")
}

func TestShouldFallbackTaskError(t *testing.T) {
	cases := []struct {
		name    string
		taskErr *dto.TaskError
		want    bool
	}{
		{"上游 400 拒绝（未受理）", &dto.TaskError{StatusCode: http.StatusBadRequest}, true},
		{"上游 422 拒绝（未受理）", &dto.TaskError{StatusCode: http.StatusUnprocessableEntity}, true},
		{"本地校验 400", &dto.TaskError{StatusCode: http.StatusBadRequest, LocalError: true}, false},
		{"408 提交结果未知", &dto.TaskError{StatusCode: http.StatusRequestTimeout}, false},
		{"425 过早", &dto.TaskError{StatusCode: http.StatusTooEarly}, false},
		{"429 限流", &dto.TaskError{StatusCode: http.StatusTooManyRequests}, false},
		{"499 客户端断开", &dto.TaskError{StatusCode: service.ClientClosedRequestStatusCode}, false},
		{"500 上游报错（未受理）", &dto.TaskError{StatusCode: http.StatusInternalServerError}, true},
		{"502 上游报错（未受理）", &dto.TaskError{StatusCode: http.StatusBadGateway}, true},
		{"503 上游无可用渠道（未受理）", &dto.TaskError{StatusCode: http.StatusServiceUnavailable}, true},
		{"504 提交结果未知", &dto.TaskError{StatusCode: http.StatusGatewayTimeout}, false},
		{"524 Cloudflare 超时（结果未知）", &dto.TaskError{StatusCode: 524}, false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target, ok := shouldFallbackTaskError(tc.taskErr, "z-seedance-2.6", "seedance2.5-特惠")
			assert.Equal(t, tc.want, ok)
			if tc.want {
				assert.Equal(t, "seedance-2.6-m3", target)
			} else {
				assert.Empty(t, target)
			}
		})
	}
}

func TestBuildFallbackTaskBodyNormalizesM3Contract(t *testing.T) {
	raw := `{"model":"z-seedance-2.6","prompt":"一只猫","seconds":"10","duration":10,` +
		`"resolution":"720P","ratio":"21:9","seed":42,` +
		`"media":[{"type":"reference_video","url":"https://cdn.example.com/ref.mp4"}],` +
		`"metadata":{"input":{"media":[{"type":"reference_image","url":"https://cdn.example.com/a.png"}]}}}`
	out, err := buildFallbackTaskBody([]byte(raw), "seedance-2.6-m3")
	require.NoError(t, err)

	var decoded map[string]interface{}
	require.NoError(t, common.Unmarshal(out, &decoded))
	assert.Equal(t, "seedance-2.6-m3", decoded["model"])
	assert.Equal(t, "720p", decoded["resolution"], "m3 统一合同收小写档位")
	assert.Equal(t, float64(10), decoded["duration"])
	assert.Equal(t, "21:9", decoded["ratio"])
	assert.Equal(t, float64(42), decoded["seed"])
	assert.Equal(t, "一只猫", decoded["prompt"])
	assert.NotNil(t, decoded["media"], "参考视频必须原样带过去")
	assert.NotNil(t, decoded["metadata"], "metadata 里的 ArcReel 素材位置必须保留")

	for rawRes, want := range map[string]string{
		"1080P": "1080p",
		"720":   "720p",
		"720p":  "720p",
	} {
		body := `{"model":"z-seedance-2.6","prompt":"p","resolution":"` + rawRes + `"}`
		out, err := buildFallbackTaskBody([]byte(body), "seedance-2.6-m3")
		require.NoError(t, err)
		var got map[string]interface{}
		require.NoError(t, common.Unmarshal(out, &got))
		assert.Equal(t, want, got["resolution"], "raw=%q", rawRes)
	}
}

// 兜底重发必须原样保留客户数字，不能经 float64 中转：
// seed 超过 2^53 时 float64 会丢低位，成片与客户预期不一致且不可复现。
func TestBuildFallbackTaskBodyPreservesNumbers(t *testing.T) {
	raw := `{"model":"z-seedance-2.6","prompt":"p","duration":10,"seed":9223372036854775807,` +
		`"custom_float":0.30000000000000004,"custom_exp":1e21}`
	out, err := buildFallbackTaskBody([]byte(raw), "seedance-2.6-m3")
	require.NoError(t, err)

	text := string(out)
	assert.Contains(t, text, "9223372036854775807", "seed 必须逐字节保留")
	assert.Contains(t, text, "0.30000000000000004", "浮点字面量不能被 float64 重排")
	assert.Contains(t, text, "1e21", "科学计数法按原始数值语义保留")
	assert.Contains(t, text, `"model":"seedance-2.6-m3"`)
	assert.NotContains(t, text, "9.223372036854776e+18", "不能出现 float64 失真后的形态")
}

// resolution 缺失或不是字符串时不能凭空补档位：
// m3 的档位决定单价，猜一个就会错价；客户给的非字符串值原样保留。
func TestBuildFallbackTaskBodyDoesNotInventResolution(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"缺失", `{"model":"z-seedance-2.6","prompt":"p"}`, ""},
		{"数字", `{"model":"z-seedance-2.6","prompt":"p","resolution":720}`, "720"},
		{"null", `{"model":"z-seedance-2.6","prompt":"p","resolution":null}`, "null"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := buildFallbackTaskBody([]byte(tc.raw), "seedance-2.6-m3")
			require.NoError(t, err)
			var decoded map[string]json.RawMessage
			require.NoError(t, common.Unmarshal(out, &decoded))
			raw, exists := decoded["resolution"]
			if tc.want == "" {
				assert.False(t, exists)
				return
			}
			assert.Equal(t, tc.want, string(raw), "非字符串档位不能被改写")
		})
	}
}

func TestApplyTaskSubmitFallbackSwitchesModelAndPreservesSourceBilling(t *testing.T) {
	body := `{"model":"z-seedance-2.6","prompt":"猫","duration":10,"seconds":"10",` +
		`"resolution":"720P","ratio":"9:16","media":[{"type":"reference_video","url":"https://cdn.example.com/ref.mp4"}]}`
	c, info, retryParam := newFallbackTestCtx(t, body)
	taskErr := &dto.TaskError{StatusCode: http.StatusBadRequest, Message: "youzan wan3 rejected the request: x"}

	ok := applyTaskSubmitFallback(c, info, retryParam, taskErr)
	require.True(t, ok)

	assert.Equal(t, "seedance-2.6-m3", info.OriginModelName, "执行模型切到 m3")
	assert.Equal(t, "seedance2.5-特惠", info.RouteOriginModel, "计费源模型保持 2.5 特惠")
	assert.Equal(t, "seedance-2.6-m3", retryParam.ModelName, "下一轮选渠道按 m3 选")

	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	raw, err := storage.Bytes()
	require.NoError(t, err)
	var got map[string]interface{}
	require.NoError(t, common.Unmarshal(raw, &got))
	assert.Equal(t, "seedance-2.6-m3", got["model"])
	assert.Equal(t, "720p", got["resolution"])

	seconds, hasSeconds := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSecondsOverride)
	require.True(t, hasSeconds, "必须把源模型口径秒数带进兜底轮（含参考视频秒数）")
	assert.Equal(t, 15.0, seconds)
	sizeRatio, hasSize := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSizeRatio)
	require.True(t, hasSize)
	assert.Equal(t, 1.0, sizeRatio, "m3 带参考视频的 1.45 倍率不能套到源模型特惠上")
}

func TestApplyTaskSubmitFallbackSkipsWhenNoSourceBillingRatios(t *testing.T) {
	c, info, retryParam := newFallbackTestCtx(t, `{"model":"z-seedance-2.6","prompt":"猫","duration":10}`)
	info.PriceData.OtherRatios = nil
	taskErr := &dto.TaskError{StatusCode: http.StatusBadRequest}

	assert.False(t, applyTaskSubmitFallback(c, info, retryParam, taskErr),
		"拿不到源模型计费口径时不能兜底，否则会按 m3 单价扣费")
	assert.Equal(t, "z-seedance-2.6", info.OriginModelName)
}
