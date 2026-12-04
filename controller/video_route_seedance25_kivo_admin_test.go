package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 「seedance-2.5-kivo → seedance-2-5」开关的管理端测试（2026-12-04）。

func TestDoubaoRouteAdminStateReportsSeedance25Kivo(t *testing.T) {
	// 快照是扁平 gin.H：本开关的字段若不加前缀，会覆盖促销族的 target_model。
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"cp-seedance-2.5","seedance25_kivo_enabled":true}`)

	state := doubaoRouteAdminState()

	assert.Equal(t, true, state["seedance25_kivo_enabled"])
	assert.Equal(t, []string{"seedance-2.5-kivo"}, state["seedance25_kivo_source_models"])
	assert.Equal(t, "seedance-2-5", state["seedance25_kivo_target_model"])
	assert.Equal(t, "cp-seedance-2.5", state["target_model"],
		"促销族的目标模型不能被本开关覆盖")
}

func TestDoubaoRouteAdminStateSeedance25KivoDefaultsOff(t *testing.T) {
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"seedance-2-5"}`)

	state := doubaoRouteAdminState()

	assert.Equal(t, false, state["seedance25_kivo_enabled"])
}

// 缺字段必须 400：少写 enabled 不能被当成「关闭」静默落库。
func TestSetSeedance25KivoAdminRejectsMissingEnabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo", strings.NewReader(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")

	SetSeedance25KivoAdmin(c)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":false`)
	assert.Contains(t, recorder.Body.String(), "enabled")
}

// 成功路径：保存的策略必须带上 kivo 开关，且不改动 T3/T5 等其它开关（不互斥），
// 审计带源/目标模型。
func TestSetSeedance25KivoAdminSavesAndAudits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"seedance-2-5","t3t5_seedance25_enabled":true}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo", strings.NewReader(`{"enabled":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	audited := ""
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error {
			saved = policy
			return nil
		},
		func(_ *gin.Context, action string, params map[string]interface{}) {
			audited = action
			assert.Equal(t, []string{"seedance-2.5-kivo"}, params["source_models"])
			assert.Equal(t, "seedance-2-5", params["target_model"])
			assert.Equal(t, true, params["enabled"])
		})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.True(t, saved.Seedance25KivoEnabled, "保存的策略必须带上开关")
	assert.True(t, saved.T3T5Seedance25Enabled,
		"不同商品不互斥：打开 kivo 不能让 T3/T5 开关被关掉")
	assert.Equal(t, "video_route.seedance25_kivo_switch", audited)
	assert.Contains(t, recorder.Body.String(), "seedance25_kivo_enabled")
}

func TestSetSeedance25KivoAdminSavesOff(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"seedance-2-5","seedance25_kivo_enabled":true}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo", strings.NewReader(`{"enabled":false}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.False(t, saved.Seedance25KivoEnabled)
}
