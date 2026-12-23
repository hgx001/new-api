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
