package seedanceroute_setting

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func restorePolicyAfter(t *testing.T) {
	t.Helper()
	previous := Get()
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = UpdateFromJSONString(string(restored))
	})
}

func TestPromo25ManualDefaultDisabled(t *testing.T) {
	restorePolicyAfter(t)
	require.NoError(t, UpdateFromJSONString(`{}`))
	assert.False(t, IsPromo25ManualEnabled())
	assert.Empty(t, Promo25ManualTargetModel())
	assert.Empty(t, ResolvePromo25ManualTarget("z-seedance-2.6"),
		"总开关关闭时请求级 route_target 也不生效")
	assert.True(t, IsPromo25ManualSource("seedance2.5-特惠"))
	assert.False(t, IsPromo25ManualSource("seedance2.5-活动"))
	assert.False(t, IsPromo25ManualSource("sd-seedance-2.0fast"))
}

func TestPromo25ManualWhitelist(t *testing.T) {
	expected := []string{
		"z-seedance-2.6", "seedance2.5-特惠", "seedance-2-5-flash",
		"seedance-2.0fast", "seedance-2-0", "wan3.0-video-px", "hk-wan3",
	}
	assert.Equal(t, expected, Promo25ManualTargets())
	for _, m := range expected {
		assert.Equal(t, m, NormalizePromo25ManualTarget(" "+m+" "))
	}
	assert.Empty(t, NormalizePromo25ManualTarget("gpt-4o"))
	assert.Empty(t, NormalizePromo25ManualTarget("seedance-2-0-fast"), "旧名 seedance-2-0-fast 已停用，不在白名单")
}

func TestPromo25ManualResolvePriorityAndNormalization(t *testing.T) {
	restorePolicyAfter(t)
	require.NoError(t, UpdateFromJSONString(`{"promo25_manual_enabled":true,"promo25_manual_target":"hk-wan3"}`))
	assert.True(t, IsPromo25ManualEnabled())
	assert.Equal(t, "hk-wan3", Promo25ManualTargetModel())
	// 请求级覆盖优先
	assert.Equal(t, "seedance-2-5-flash", ResolvePromo25ManualTarget("seedance-2-5-flash"))
	// 非法请求级值回落后台默认
	assert.Equal(t, "hk-wan3", ResolvePromo25ManualTarget("gpt-4o"))

	// UpdateFromJSONString 遇到非法目标：清空目标并关开关
	require.NoError(t, UpdateFromJSONString(`{"promo25_manual_enabled":true,"promo25_manual_target":"unknown"}`))
	assert.False(t, IsPromo25ManualEnabled())
	assert.Empty(t, Promo25ManualTargetModel())
}

func TestWithPromo25ManualRoutePreservesOtherPolicyFields(t *testing.T) {
	restorePolicyAfter(t)
	require.NoError(t, UpdateFromJSONString(`{
		"enabled": true,
		"source_model": "seedance2.5-特惠",
		"target_model": "seedance-2-5",
		"tiktok_fast_reroute_enabled": true,
		"tiktok_fast_reroute_target": "sd-seedance-2.0mini"
	}`))
	out := WithPromo25ManualRoute(true, "wan3.0-video-px")
	assert.True(t, out.Promo25ManualEnabled)
	assert.Equal(t, "wan3.0-video-px", out.Promo25ManualTarget)
	assert.Equal(t, "seedance-2-5", out.TargetModel)
	// 不碰 TikTok 快档的手动改派开关
	assert.True(t, out.TiktokFastRerouteEnabled)
	assert.Equal(t, "sd-seedance-2.0mini", out.TiktokFastRerouteTarget)

	// 目标为空时开关强制归一为关
	emptyTarget := WithPromo25ManualRoute(true, "")
	assert.False(t, emptyTarget.Promo25ManualEnabled)
	assert.Empty(t, emptyTarget.Promo25ManualTarget)
}
