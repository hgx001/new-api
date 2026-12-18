package happywanroute_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 配对的默认值与开关语义。
func TestDefaultPolicyIsOff(t *testing.T) {
	policy := Get()
	assert.False(t, policy.Enabled, "默认关闭：发版不应改变生产交付，由运维显式打开")
	assert.Equal(t, TargetHappyWanOrbi, policy.Pairs[SourceHappyWan])
	assert.Equal(t, TargetZHappyWanPrime, policy.Pairs[SourceHappyWanPrime])
	assert.Equal(t, int64(defaultFailureWindowSeconds), policy.FailureWindowSeconds)
	assert.Equal(t, defaultFailureThreshold, policy.FailureThreshold)
	assert.Equal(t, int64(defaultOpenSeconds), policy.OpenSeconds)

	// 关闭状态下一律不分流。
	if _, ok := TargetFor(SourceHappyWan); ok {
		t.Fatal("默认关闭时不应该分流")
	}
}

// 打开后配对生效；删掉某一对只关那一对。
func TestTargetForAndSourceFor(t *testing.T) {
	t.Cleanup(func() {
		encoded := MarshalJSONString()
		require.NotEmpty(t, encoded)
	})
	require.NoError(t, UpdateFromJSONString(`{"enabled":true,"pairs":{"happywan":"happywan-orbi","happywan-prime":"z-happywan-prime"}}`))
	t.Cleanup(func() {
		require.NoError(t, UpdateFromJSONString(`{"enabled":false,"pairs":{"happywan":"happywan-orbi","happywan-prime":"z-happywan-prime"}}`))
	})

	target, ok := TargetFor("happywan")
	require.True(t, ok)
	assert.Equal(t, "happywan-orbi", target)

	source, ok := SourceFor("z-happywan-prime")
	require.True(t, ok)
	assert.Equal(t, "happywan-prime", source)

	// 目标模型自己再调一次不该被当成源模型改派。
	if _, ok := TargetFor("happywan-orbi"); ok {
		t.Fatal("目标模型不是源模型")
	}
	// 无关模型不分流。
	if _, ok := TargetFor("wan3.0-video"); ok {
		t.Fatal("无关模型不应分流")
	}

	require.NoError(t, UpdateFromJSONString(`{"enabled":true,"pairs":{"happywan-prime":"z-happywan-prime"}}`))
	if _, ok := TargetFor("happywan"); ok {
		t.Fatal("pairs 里删掉的那一对不应再分流")
	}
}

// 熔断：窗口内累计到阈值才打开，打开后到点自动半开。
func TestBreaker(t *testing.T) {
	target := TargetHappyWanOrbi
	ResetBreaker(target)
	t.Cleanup(func() { ResetBreaker(target) })

	now := int64(1_800_000_000)
	// 阈值默认 2：第一次不打开。
	opened, _ := RecordFallbackSuccess(target, now, "上游 400 拒单")
	assert.False(t, opened)
	open, _, _ := BreakerOpen(target, now)
	assert.False(t, open)

	// 第二次（窗口内）打开，截止 = now + OpenSeconds。
	opened, until := RecordFallbackSuccess(target, now+60, "上游 400 拒单")
	require.True(t, opened)
	assert.Equal(t, now+60+defaultOpenSeconds, until)

	open, gotUntil, reason := BreakerOpen(target, now+120)
	require.True(t, open)
	assert.Equal(t, until, gotUntil)
	assert.Equal(t, "上游 400 拒单", reason)

	// 到点自动半开。
	open, _, _ = BreakerOpen(target, until+1)
	assert.False(t, open)

	// 窗口外的旧计数不算数。
	ResetBreaker(target)
	RecordFallbackSuccess(target, now, "x")
	// 距上一次已超过 10 分钟窗口 —— 这次是「窗口内第 1 次」，不打开。
	opened, _ = RecordFallbackSuccess(target, now+defaultFailureWindowSeconds+1, "x")
	assert.False(t, opened)

	// 运维手动清除。
	open, _, _ = BreakerOpen(target, now+defaultFailureWindowSeconds+2)
	assert.False(t, open)
}
