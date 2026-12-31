package happywanm1route_setting

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// happywan / happywan-prime 主力 m1 路由的开关与熔断（2026-12-31）。
//
// 熔断信号是「m1 确定性未受理 → 常驻模型重提成功」：
// 只有在原模型上一把就过了，才说明请求合法、确实是 m1 拒单；
// 兜底也失败更像客户参数问题，不能据此把好链路关掉。
func TestBreakerOpensAfterThresholdAndExpires(t *testing.T) {
	ResetBreaker("happywan-m1")
	defer ResetBreaker("happywan-m1")

	require.True(t, IsEnabled(), "主力路由默认开启")
	open, _, reason := BreakerOpen("happywan-m1", 1000)
	assert.False(t, open)
	assert.Empty(t, reason)

	opened, until := RecordFallbackSuccess("happywan-m1", 1000, "m1 拒单")
	assert.False(t, opened)
	assert.Zero(t, until)
	opened, until = RecordFallbackSuccess("happywan-m1", 1010, "m1 拒单")
	assert.True(t, opened)
	assert.Equal(t, int64(1010+defaultOpenSeconds), until)

	open, _, reason = BreakerOpen("happywan-m1", 1011)
	assert.True(t, open)
	assert.Equal(t, "m1 拒单", reason)
	assert.Equal(t, int64(1010+defaultOpenSeconds), until)

	// 熔断到期后自动半开，允许重新验证 m1。
	open, until, _ = BreakerOpen("happywan-m1", until+1)
	assert.False(t, open)
	assert.Zero(t, until)
}

func TestBreakerIsPerTargetAndRespectsWindow(t *testing.T) {
	ResetBreaker("happywan-m1")
	ResetBreaker("happywan-prime-m1")
	defer ResetBreaker("happywan-m1")
	defer ResetBreaker("happywan-prime-m1")

	// 超过窗口的旧计数不参与熔断。
	RecordFallbackSuccess("happywan-m1", 1000, "old")
	opened, _ := RecordFallbackSuccess("happywan-m1", 1000+defaultFailureWindowSeconds+1, "new")
	assert.False(t, opened)
	// prime 独立计数，不受标准版影响。
	opened, _ = RecordFallbackSuccess("happywan-prime-m1", 1010, "prime")
	assert.False(t, opened)
	opened, _ = RecordFallbackSuccess("happywan-prime-m1", 1020, "prime")
	assert.True(t, opened)
	open, _, _ := BreakerOpen("happywan-m1", 1021)
	assert.False(t, open)
}

func TestUpdateFromJSONString(t *testing.T) {
	before := Get()
	defer func() { require.NoError(t, UpdateFromJSONString(marshal(before))) }()

	require.NoError(t, UpdateFromJSONString(`{"enabled":false,"failure_window_seconds":30,"failure_threshold":1,"open_seconds":45}`))
	p := Get()
	assert.False(t, p.Enabled)
	assert.Equal(t, int64(30), p.FailureWindowSeconds)
	assert.Equal(t, 1, p.FailureThreshold)
	assert.Equal(t, int64(45), p.OpenSeconds)
	assert.False(t, IsEnabled())

	require.NoError(t, UpdateFromJSONString(`{"enabled":true}`))
	assert.True(t, IsEnabled())
	assert.Equal(t, int64(defaultFailureWindowSeconds), Get().FailureWindowSeconds)
	assert.Greater(t, time.Now().Unix(), int64(0))
}

func marshal(p Policy) string {
	encoded, err := common.Marshal(p)
	if err != nil {
		return `{}`
	}
	return string(encoded)
}
