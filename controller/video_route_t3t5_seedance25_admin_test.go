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

// 「MegaAI T3/T5 → seedance-2-5」开关的管理端测试（2026-12-04）。

func TestDoubaoRouteAdminStateReportsT3T5Seedance25(t *testing.T) {
	// 促销族的目标刻意配成另一个名字：快照是扁平结构，
	// 本开关的字段若不加前缀就会把促销族的 target_model 覆盖掉。
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"cp-seedance-2.5","t3t5_seedance25_enabled":true}`)

	state := doubaoRouteAdminState()

	assert.Equal(t, true, state["t3t5_seedance25_enabled"])
	assert.Equal(t, []string{"T3-seedance-2.5-flash", "T5-seedance-2.5"},
		state["t3t5_seedance25_source_models"])
	assert.Equal(t, "seedance-2-5", state["t3t5_seedance25_target_model"])
	assert.Equal(t, "cp-seedance-2.5", state["target_model"],
		"促销族的目标模型不能被本开关覆盖")
}

func TestDoubaoRouteAdminStateT3T5Seedance25DefaultsOff(t *testing.T) {
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"seedance-2-5"}`)

	state := doubaoRouteAdminState()

	assert.Equal(t, false, state["t3t5_seedance25_enabled"])
}

// 缺字段必须 400：少写 enabled 不能被当成「关闭」静默落库。
func TestSetT3T5Seedance25AdminRejectsMissingEnabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/t3t5-seedance25", strings.NewReader(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")

	SetT3T5Seedance25Admin(c)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":false`)
	assert.Contains(t, recorder.Body.String(), "enabled")
}

// 成功路径：保存的策略必须带上开关，且不改动任何其它开关（不互斥），审计带源/目标模型。
func TestSetT3T5Seedance25AdminSavesAndAudits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"seedance-2-5","wan3_guanwang_tj_enabled":true}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/t3t5-seedance25", strings.NewReader(`{"enabled":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	audited := ""
	setT3T5Seedance25Admin(c,
		func(policy seedanceroute_setting.Policy) error {
			saved = policy
			return nil
		},
		func(_ *gin.Context, action string, params map[string]interface{}) {
			audited = action
			assert.Equal(t, []string{"T3-seedance-2.5-flash", "T5-seedance-2.5"}, params["source_models"])
			assert.Equal(t, "seedance-2-5", params["target_model"])
			assert.Equal(t, true, params["enabled"])
		})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.True(t, saved.T3T5Seedance25Enabled, "保存的策略必须带上开关")
	assert.True(t, saved.Wan3GuanwangTJEnabled,
		"不同商品不互斥：打开 T3/T5 不能让万相客美开关被关掉")
	assert.Equal(t, "video_route.t3t5_seedance25_switch", audited)
	assert.Contains(t, recorder.Body.String(), "t3t5_seedance25_enabled")
}

func TestSetT3T5Seedance25AdminSavesOff(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"seedance-2-5","t3t5_seedance25_enabled":true}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/t3t5-seedance25", strings.NewReader(`{"enabled":false}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setT3T5Seedance25Admin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.False(t, saved.T3T5Seedance25Enabled)
}
