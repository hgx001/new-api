package controller

// seedance2.5-特惠 手动优先路由管理接口回归（2026-12-25）。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

func seedPromo25ManualPolicy(t *testing.T) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	payload := map[string]interface{}{
		"enabled":         true,
		"source_model":    "seedance2.5-特惠",
		"target_model":    "seedance-2-5",
		"source_overrides": map[string]interface{}{
			"seedance2.5-特惠": map[string]interface{}{
				"promo_resident_model": "z-seedance-2.6",
			},
		},
		"tiktok_fast_reroute_enabled": true,
		"tiktok_fast_reroute_target":  "sd-seedance-2.0mini",
	}
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		restored, _ := json.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
}

func callPromo25ManualAdmin(t *testing.T, body string) (*httptest.ResponseRecorder, map[string]interface{}, seedanceroute_setting.Policy) {
	t.Helper()
	originalProbe := failoverChannelProbe
	failoverChannelProbe = func(*gin.Context, string) bool { return true }
	t.Cleanup(func() { failoverChannelProbe = originalProbe })

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/video-route/policy/promo25-manual",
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
	setPromo25ManualRouteAdmin(ctx, save, func(*gin.Context, string, map[string]interface{}) {})

	var out map[string]interface{}
	if recorder.Body.Len() > 0 {
		var envelope struct {
			Data map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err == nil {
			out = envelope.Data
		}
	}
	return recorder, out, saved
}

func TestPromo25ManualAdminEnableAndSwitchTarget(t *testing.T) {
	seedPromo25ManualPolicy(t)

	rec, out, saved := callPromo25ManualAdmin(t, `{"enabled":true,"target":"seedance-2.6-flash-m1"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, true, out["promo25_manual_enabled"])
	assert.Equal(t, "seedance-2.6-flash-m1", out["promo25_manual_target"])
	assert.Equal(t, "seedance2.5-特惠", out["promo25_manual_source"])
	assert.Equal(t, true, saved.Promo25ManualEnabled)
	// 其它配置不被清空
	assert.Equal(t, "seedance-2-5", saved.TargetModel)
	assert.True(t, saved.TiktokFastRerouteEnabled)

	// 切目标不动开关
	rec, _, saved = callPromo25ManualAdmin(t, `{"target":"z-seedance-2.6"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, saved.Promo25ManualEnabled)
	assert.Equal(t, "z-seedance-2.6", saved.Promo25ManualTarget)

	// 关开关保留预选目标
	rec, out, saved = callPromo25ManualAdmin(t, `{"enabled":false}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, saved.Promo25ManualEnabled)
	assert.Equal(t, false, out["promo25_manual_enabled"])
}

func TestPromo25ManualAdminEnableWithoutTargetDefaultsToM1(t *testing.T) {
	seedPromo25ManualPolicy(t)
	rec, out, saved := callPromo25ManualAdmin(t, `{"enabled":true}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, saved.Promo25ManualEnabled)
	assert.Equal(t, "seedance-2.6-flash-m1", saved.Promo25ManualTarget,
		"只开开关不传 target 时默认落到 seedance-2.6-flash-m1")
	assert.Equal(t, "seedance-2.6-flash-m1", out["promo25_manual_target"])
}

func TestPromo25ManualAdminRejectsInvalidTargetAndEmptyBody(t *testing.T) {
	seedPromo25ManualPolicy(t)
	rec, _, saved := callPromo25ManualAdmin(t, `{"enabled":true,"target":"gpt-4o"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.False(t, saved.Promo25ManualEnabled)

	// 已下线的目标必须被拒绝（不能留着旧按钮继续写进 option）
	for _, removed := range []string{"seedance-2-5-flash", "seedance-2.0fast", "seedance-2-0", "wan3.0-video-px", "hk-wan3"} {
		rec, _, saved = callPromo25ManualAdmin(t, `{"enabled":true,"target":"`+removed+`"}`)
		require.Equal(t, http.StatusBadRequest, rec.Code, removed)
		assert.False(t, saved.Promo25ManualEnabled)
	}

	rec, _, _ = callPromo25ManualAdmin(t, `{}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestPromo25ManualAdminStateMergedIntoPolicySnapshot(t *testing.T) {
	seedPromo25ManualPolicy(t)
	state := doubaoRouteAdminState()
	assert.Contains(t, state, "promo25_manual_enabled")
	assert.Contains(t, state, "promo25_manual_targets")
	assert.Equal(t, seedanceroute_setting.Promo25ManualTargets(), state["promo25_manual_targets"])
}
