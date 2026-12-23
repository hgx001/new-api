package controller

// seedance-2.0fast 的「豆包优先 / 失败兜底 m1」测试（2026-12-22 用户口径）。
//
// 与 relay_task_fallback_test.go 里那套（特惠 → z-seedance-2.6 → m3）的区别：
//   - 直连也要兜底（本商品从第一天起就是两链路设计），不要求 RouteOriginModel；
//   - 两条链路同价同档（480p ¥0.11 / 720p ¥0.18），兜底不改客户账单。

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/task/megabyai"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaskSubmitFallbackTargetSeedance20Fast(t *testing.T) {
	for _, routeOrigin := range []string{"", "seedance2.5-特惠", "seedance-2.0fast"} {
		target, ok := taskSubmitFallbackTarget("seedance-2.0fast", routeOrigin)
		require.True(t, ok, "routeOrigin=%q", routeOrigin)
		assert.Equal(t, seedanceroute_setting.Seedance20FastM1FallbackModel, target)
	}

	_, ok := taskSubmitFallbackTarget("seedance-2.0-fast-m1", "")
	assert.False(t, ok, "m1 自己失败不再兜底（防套娃）")
}

func TestShouldFallbackTaskErrorSeedance20Fast(t *testing.T) {
	cases := []struct {
		status int
		want   bool
		why    string
	}{
		{http.StatusBadRequest, true, "上游 400 = 确定未受理，可以重提"},
		{http.StatusUnprocessableEntity, true, "422 = 参数被拒，可以重提"},
		{http.StatusRequestTimeout, false, "408 = 提交结果未知，重提会重复扣费"},
		{http.StatusTooManyRequests, false, "429 = 限流，不能绕过"},
		{http.StatusBadGateway, true, "502 上游报错 = 未受理，可以重提"},
		{http.StatusServiceUnavailable, true, "503 上游报错 = 未受理，可以重提"},
		{http.StatusGatewayTimeout, false, "504 提交结果未知，重提会重复扣费"},
		{524, false, "524 提交结果未知，重提会重复扣费"},
	}
	for _, tc := range cases {
		taskErr := &dto.TaskError{StatusCode: tc.status}
		target, ok := shouldFallbackTaskError(taskErr, "seedance-2.0fast", "")
		assert.Equal(t, tc.want, ok, tc.why)
		if tc.want {
			assert.Equal(t, seedanceroute_setting.Seedance20FastM1FallbackModel, target)
		}
	}

	localErr := &dto.TaskError{StatusCode: http.StatusBadRequest, LocalError: true}
	_, ok := shouldFallbackTaskError(localErr, "seedance-2.0fast", "")
	assert.False(t, ok, "本地校验 400 不能兜底（上游根本没收到请求）")
}

// 直连兜底后：对客模型/计费原点仍是 seedance-2.0fast，执行模型是 m1。
func TestApplyTaskSubmitFallbackKeepsSeedance20FastAsOrigin(t *testing.T) {
	body := `{"model":"seedance-2.0fast","prompt":"猫","duration":5,"resolution":"720P",` +
		`"images":["https://cdn.example.com/a.png"]}`
	c, info, retryParam := newFallbackTestCtx(t, body)
	info.OriginModelName = "seedance-2.0fast"
	info.RouteOriginModel = "" // 直连
	info.PriceData.OtherRatios = map[string]float64{"seconds": 5, "size": 0.18 / 0.11}
	taskErr := &dto.TaskError{StatusCode: http.StatusBadRequest, Message: "doubao rejected"}

	ok := applyTaskSubmitFallback(c, info, retryParam, taskErr)
	require.True(t, ok)
	assert.Equal(t, "seedance-2.0-fast-m1", info.OriginModelName, "执行模型切到 m1")
	assert.Equal(t, "seedance-2.0fast", info.RouteOriginModel,
		"直连单也要把客户请求的模型记成原点（否则任务/日志变 m1）")
	// context key 也必须写：第二轮 RelayTaskSubmit 会用它无条件覆盖结构体，
	// 只写结构体的话响应/任务里的模型会变成 m1（2026-12-22 生产实测）。
	assert.Equal(t, "seedance-2.0fast",
		common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel),
		"计费原点必须同步到 context key")
	assert.Equal(t, "seedance-2.0-fast-m1", retryParam.ModelName)

	seconds, hasSeconds := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSecondsOverride)
	require.True(t, hasSeconds, "源口径秒数必须带进兜底轮")
	assert.Equal(t, 5.0, seconds)
	sizeRatio, hasSize := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSizeRatio)
	require.True(t, hasSize)
	assert.InDelta(t, 0.18/0.11, sizeRatio, 1e-9, "720p 倍率按源模型口径覆写")

	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	raw, err := storage.Bytes()
	require.NoError(t, err)
	var got map[string]interface{}
	require.NoError(t, common.Unmarshal(raw, &got))
	assert.Equal(t, "seedance-2.0-fast-m1", got["model"])
	assert.Equal(t, "720p", got["resolution"], "resolution 归一成小写档位")
}

// 聚合商品 seedance-2.6-flash（2026-12-23）：执行档恒为便宜的 m1，
// 失败兜底到贵的 m3；480p 请求不兜底（m3 没有 480p 档）。
func TestSeedance26FlashAggregateFallbackTargetAnd480pGate(t *testing.T) {
	target, ok := taskSubmitFallbackTarget(seedanceroute_setting.Seedance26FlashModel,
		seedanceroute_setting.Seedance26FlashModel)
	require.True(t, ok, "聚合商品必须有兜底目标")
	assert.Equal(t, seedanceroute_setting.Seedance26FlashM3FallbackModel, target,
		"兜底到贵的 m3（用对外公开名，不是上游真名）")

	// 480p 档位闸：命中 m3 目标但请求是 480p → 不兜底。
	raw := []byte(`{"model":"seedance-2.6-flash","prompt":"p","resolution":"480p","duration":5}`)
	assert.Equal(t, "480p", fallbackTaskResolution(raw))
	assert.Equal(t, "", fallbackTaskResolution([]byte(`{"model":"m","prompt":"p"}`)))

	// 720p 请求照旧兜底：档位闸只拦 480p。
	for _, res := range []string{"720p", "1080p", "720P"} {
		assert.NotEmpty(t, fallbackTaskResolution([]byte(`{"resolution":"`+res+`"}`)))
	}
}

// 常量一致性：接缝处重复写的名字必须与 megabyai 常量同值。
func TestSeedance26FlashConstsStayInSync(t *testing.T) {
	assert.Equal(t, megabyai.Seedance26FlashM1Model, seedanceroute_setting.Seedance26FlashM1Model)
	assert.Equal(t, megabyai.Seedance26M3Model, seedanceroute_setting.Seedance26FlashM3FallbackModel,
		"兜底目标必须是公开名 seedance-2.6-m3（上游真名在我们的渠道里不存在）")
}

// 480p 档位闸的写法归一：客户可能写 "480"、"480P"，也可能干脆不写
// （聚合商品缺省就是 480p，第一轮已按 480p 显式下发）。
// 三种都必须被认成 480p，否则第二轮 m3 会用它的缺省 720p 执行、
// 计费仍按 480p 倍率收 —— 收 0.14 付 0.16，实亏。
func TestFallbackTaskResolutionNormalization(t *testing.T) {
	for _, raw := range []string{
		`{"resolution":"480p"}`,
		`{"resolution":"480P"}`,
		`{"resolution":"480"}`,
	} {
		assert.Equal(t, "480p", fallbackTaskResolution([]byte(raw)), raw)
	}
	for _, raw := range []string{`{"resolution":"720"}`} {
		assert.Equal(t, "720p", fallbackTaskResolution([]byte(raw)))
	}
	assert.Equal(t, "", fallbackTaskResolution([]byte(`{"prompt":"p"}`)),
		"没写分辨率时这里返回空串，由档位闸按缺省 480p 处理（见下一行断言）")
}
