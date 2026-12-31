package controller

import (
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/happywanm1route_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func nowUnix() int64 { return time.Now().Unix() }

// happywan / happywan-prime 主力 m1 确定性未受理 → 常驻模型重提一次（2026-12-31）。
// 用户口径：接受常驻模型上游成本；用「兜底成功」信号驱动熔断，避免 m1 持续拒单
// 时每单都先撞一次失败再重提。
func TestHappyWanM1FallbackTarget(t *testing.T) {
	for _, tc := range []struct {
		execModel, routeOrigin, want string
		ok                           bool
	}{
		{"happywan-m1", "happywan", "happywan", true},
		{"happywan-prime-m1", "happywan-prime", "happywan-prime", true},
		{"happywan-m1", "happywan-prime", "", false},
		{"happywan-m1", "", "", false},
		{"happywan-prime-m1", "", "", false},
		{"o-happywan", "happywan", "", false},
	} {
		t.Run(tc.execModel+"_"+tc.routeOrigin, func(t *testing.T) {
			target, ok := happywanM1FallbackTarget(tc.execModel, tc.routeOrigin)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, target)
		})
	}
}

func TestShouldFallbackHappyWanM1Error(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		local  bool
		want   bool
	}{
		{"upstream_400", http.StatusBadRequest, false, true},
		{"upstream_503", http.StatusServiceUnavailable, false, true},
		{"timeout_408", http.StatusRequestTimeout, false, false},
		{"rate_limit_429", http.StatusTooManyRequests, false, false},
		{"gateway_timeout_504", http.StatusGatewayTimeout, false, false},
		{"client_closed_499", 499, false, false},
		{"local_error", http.StatusBadRequest, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			taskErr := &dto.TaskError{StatusCode: tc.status, LocalError: tc.local}
			target, ok := shouldFallbackTaskErrorWithContext(nil, taskErr, "happywan-m1", "happywan")
			assert.Equal(t, tc.want, ok)
			if tc.want {
				assert.Equal(t, "happywan", target)
			}
		})
	}
}

func TestHappyWanM1FallbackBodyKeepsPinnedParams(t *testing.T) {
	raw := []byte(`{"model":"happywan-m1","prompt":"p","seconds":5,"resolution":"720P","ratio":"16:9"}`)
	body, err := buildFallbackTaskBody(raw, "happywan")
	require.NoError(t, err)
	var decoded map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &decoded))
	assert.Equal(t, "happywan", decoded["model"])
	assert.EqualValues(t, 5, decoded["seconds"])
	assert.Equal(t, "720p", decoded["resolution"], "有赞接受小写档位")
	assert.Equal(t, "16:9", decoded["ratio"])
	assert.Equal(t, "p", decoded["prompt"])
}

func TestApplyHappyWanM1FallbackPreservesSourceBilling(t *testing.T) {
	body := `{"model":"happywan-m1","prompt":"猫","seconds":5,"resolution":"720P","ratio":"9:16"}`
	c, info, retryParam := newFallbackTestCtx(t, body)
	info.OriginModelName = "happywan-m1"
	info.RouteOriginModel = "happywan"
	info.PriceData = types.PriceData{
		Quota:       61640,
		OtherRatios: map[string]float64{"seconds": 5, "size": 0.31 / 0.18},
	}
	retryParam.ModelName = "happywan-m1"

	ok := applyTaskSubmitFallback(c, info, retryParam, &dto.TaskError{StatusCode: http.StatusServiceUnavailable})
	require.True(t, ok)

	assert.Equal(t, "happywan", info.OriginModelName, "执行模型换回常驻 happywan")
	assert.Equal(t, "happywan", info.RouteOriginModel, "计费原点不变")
	assert.Equal(t, "happywan", retryParam.ModelName, "下一轮按源模型选渠道")
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	raw, err := storage.Bytes()
	require.NoError(t, err)
	var got map[string]interface{}
	require.NoError(t, common.Unmarshal(raw, &got))
	assert.Equal(t, "happywan", got["model"])
	assert.Equal(t, "720p", got["resolution"])
	assert.Equal(t, "9:16", got["ratio"])
	assert.EqualValues(t, 5, got["seconds"])
	seconds, hasSeconds := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSecondsOverride)
	require.True(t, hasSeconds)
	assert.Equal(t, 5.0, seconds)
	sizeRatio, hasSize := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSizeRatio)
	require.True(t, hasSize)
	assert.InDelta(t, 0.31/0.18, sizeRatio, 1e-9, "第二轮仍按源模型档位价")
}

func TestRecordHappyWanM1FallbackSuccessOpensBreaker(t *testing.T) {
	happywanm1route_setting.ResetBreaker(happywanm1route_setting.TargetHappyWanM1)
	defer happywanm1route_setting.ResetBreaker(happywanm1route_setting.TargetHappyWanM1)

	recordHappyWanM1FallbackSuccess("happywan-m1", "happywan", "m1 拒单")
	open, _, _ := happywanm1route_setting.BreakerOpen("happywan-m1", nowUnix())
	assert.False(t, open)
	recordHappyWanM1FallbackSuccess("happywan-m1", "happywan", "m1 拒单")
	open, _, _ = happywanm1route_setting.BreakerOpen("happywan-m1", nowUnix())
	assert.True(t, open)
}
