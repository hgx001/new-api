package controller

// 自营短档「档位可配」的管理接口回归（2026-12-05）。
//
// 锁三件事：
//  1. 只传 enabled（老前端/运维脚本的调用方式）时，**不得**清空其它路由配置，
//     也不得把 promo_short_own_model 抖回空值；
//  2. 非法档名（不在 Tiktok 2.0 族里）→ 400，且不落库；
//  3. 只传 model 时，开关状态与其它配置原样保留。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

// applyOwnPolicySeed 放一份已知状态，返回恢复函数。
func applyOwnPolicySeed(t *testing.T) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	payload := map[string]interface{}{
		"enabled":                  true,
		"source_model":             "seedance2.5-特惠",
		"source_models":            []string{"seedance2.5-特惠"},
		"short_trigger_seconds":    15,
		"short_fast_enabled":       true,
		"promo_short_own_enabled":  false,
		"promo_short_full_enabled": true, // 故意置 true，验证「只切档不会动互斥对家」
		"promo_short_own_model":    "",
	}
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		restored, _ := json.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
}

func callOwnAdmin(t *testing.T, body string) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	// 探针是可替换的包级 var：测试里固定返回 true，避免依赖真实渠道表
	// 与 gin 上下文的 relayInfo（单测下为 nil 会 panic）。跑完恢复。
	originalProbe := failoverChannelProbe
	failoverChannelProbe = func(*gin.Context, string) bool { return true }
	t.Cleanup(func() { failoverChannelProbe = originalProbe })

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/video-route/policy/promo-short-own",
		bytes.NewBufferString(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	save := func(p seedanceroute_setting.Policy) error {
		saved = p
		encoded, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return seedanceroute_setting.UpdateFromJSONString(string(encoded))
	}
	setPromoShortOwnAdmin(ctx, save, func(*gin.Context, string, map[string]interface{}) {})

	var out map[string]interface{}
	if recorder.Body.Len() > 0 {
		_ = json.Unmarshal(recorder.Body.Bytes(), &out)
	}
	_ = saved
	return recorder, out
}

// TestPromoShortOwnAdminEnabledOnlyKeepsOtherConfig 只传 enabled 不清空配置。
func TestPromoShortOwnAdminEnabledOnlyKeepsOtherConfig(t *testing.T) {
	applyOwnPolicySeed(t)

	recorder, _ := callOwnAdmin(t, `{"enabled":true}`)
	require.Equal(t, http.StatusOK, recorder.Code)

	policy := seedanceroute_setting.Get()
	assert.True(t, policy.PromoShortOwnEnabled, "开关应被打开")
	assert.True(t, policy.Enabled, "总开关不得被清空")
	assert.Equal(t, "seedance2.5-特惠", policy.SourceModel, "源模型不得被清空")
	assert.Equal(t, 15, policy.ShortTriggerSeconds, "短时长阈值不得被清空")
	assert.True(t, policy.ShortFastEnabled, "豆包 Fast 分支不得被清空")
	assert.False(t, policy.PromoShortFullEnabled, "打开自营档应自动关闭满血档（三选一互斥）")
	// 老调用没提档位 → 回落 fast，绝不能变成别的值。
	assert.Equal(t, constant.Tiktok20FastModel, seedanceroute_setting.PromoShortOwnTargetModel())
}

// TestPromoShortOwnAdminInvalidModelRejected 非法档名 400 且不落库。
func TestPromoShortOwnAdminInvalidModelRejected(t *testing.T) {
	applyOwnPolicySeed(t)

	recorder, _ := callOwnAdmin(t, `{"model":"gpt-4o"}`)
	require.Equal(t, http.StatusBadRequest, recorder.Code)

	policy := seedanceroute_setting.Get()
	assert.False(t, policy.PromoShortOwnEnabled, "被拒的请求不应改动开关")
	assert.Equal(t, constant.Tiktok20FastModel, seedanceroute_setting.PromoShortOwnTargetModel(),
		"被拒的请求不应改动档位")
	assert.True(t, policy.PromoShortFullEnabled, "被拒的请求不应动满血档")
}

// TestPromoShortOwnAdminModelOnlyKeepsSwitch 只切档不动开关与互斥对家。
func TestPromoShortOwnAdminModelOnlyKeepsSwitch(t *testing.T) {
	applyOwnPolicySeed(t)

	recorder, _ := callOwnAdmin(t, `{"model":"sd-seedance-2.0"}`)
	require.Equal(t, http.StatusOK, recorder.Code)

	policy := seedanceroute_setting.Get()
	assert.Equal(t, constant.Tiktok20Model, seedanceroute_setting.PromoShortOwnTargetModel())
	assert.False(t, policy.PromoShortOwnEnabled, "只切档不应打开开关")
	assert.True(t, policy.PromoShortFullEnabled, "只切档不应动满血档")
	assert.Equal(t, 15, policy.ShortTriggerSeconds, "其它配置不得被清空")
}

// TestPromoShortOwnAdminModelAndEnabledTogether 同时切档 + 开关。
func TestPromoShortOwnAdminModelAndEnabledTogether(t *testing.T) {
	applyOwnPolicySeed(t)

	recorder, _ := callOwnAdmin(t, `{"enabled":true,"model":"sd-seedance-2.0"}`)
	require.Equal(t, http.StatusOK, recorder.Code)

	policy := seedanceroute_setting.Get()
	assert.True(t, policy.PromoShortOwnEnabled)
	assert.Equal(t, constant.Tiktok20Model, seedanceroute_setting.PromoShortOwnTargetModel(),
		"同时传时档位不能被开关那步覆盖回默认")
}

// TestPromoShortOwnAdminEmptyBody 什么都不传 → 400。
func TestPromoShortOwnAdminEmptyBody(t *testing.T) {
	applyOwnPolicySeed(t)

	recorder, _ := callOwnAdmin(t, `{}`)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}
