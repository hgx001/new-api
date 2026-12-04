package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// ── 每日配额与时长窗口（2026-12-04 用户需求）──────────────────────────────

// 只传配置项、不传 enabled：允许（卡片上的输入框保存时不必顺带重发开关）。
func TestSetSeedance25KivoAdminConfigOnlyDoesNotTouchSwitch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":0}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo",
		strings.NewReader(`{"max_per_day":10}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, 10, saved.Seedance25KivoMaxPerDay)
	assert.True(t, saved.Seedance25KivoEnabled, "只改配置不该把开关关掉")
}

// 一次请求同时改开关 + 三个配置项：四个改动都必须落库（Merge 链，不许互相覆盖）。
func TestSetSeedance25KivoAdminSavesAllFieldsTogether(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],
		"target_model":"seedance-2-5","t3t5_seedance25_enabled":true}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo",
		strings.NewReader(`{"enabled":true,"max_per_day":10,"min_seconds":20,"max_seconds":30}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.True(t, saved.Seedance25KivoEnabled)
	assert.Equal(t, 10, saved.Seedance25KivoMaxPerDay)
	assert.Equal(t, 20, saved.Seedance25KivoMinSeconds)
	assert.Equal(t, 30, saved.Seedance25KivoMaxSeconds)
	assert.True(t, saved.T3T5Seedance25Enabled, "另一个开关仍不许被连坐")
}

// 负数必须 400：上限 -1 落库会被读成「不限」，运营以为限制了其实没有。
func TestSetSeedance25KivoAdminRejectsNegative(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, body := range []string{
		`{"max_per_day":-1}`,
		`{"min_seconds":-5}`,
		`{"max_seconds":-5}`,
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost,
			"/api/video-route/policy/seedance25-kivo", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		setSeedance25KivoAdmin(c,
			func(seedanceroute_setting.Policy) error {
				t.Errorf("非法请求不许落库: %s", body)
				return nil
			},
			func(*gin.Context, string, map[string]interface{}) {})

		assert.Equal(t, http.StatusBadRequest, recorder.Code, body)
	}
}

// 下限大于上限必须 400：落库会让线上「一条都不改派」，而运营看到的是自己填的两个数字。
func TestSetSeedance25KivoAdminRejectsInvertedWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"seedance25_kivo_min_seconds":0,"seedance25_kivo_max_seconds":0}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo",
		strings.NewReader(`{"min_seconds":20,"max_seconds":10}`))
	c.Request.Header.Set("Content-Type", "application/json")

	setSeedance25KivoAdmin(c,
		func(seedanceroute_setting.Policy) error {
			t.Error("非法窗口不许落库")
			return nil
		},
		func(*gin.Context, string, map[string]interface{}) {})

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "min_seconds")
}

// 手动重新打开开关 = 新的一批额度：本周期计数归零（否则昨天接满 10 条的
// kivo 今天点开也一单都送不出去）。
func TestSetSeedance25KivoAdminReopenResetsQuota(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dayKey := seedanceroute_setting.KivoSeedance25QuotaDayKey(time.Now().Unix())
	withAdminRoutePolicy(t, `{"seedance25_kivo_enabled":false,"seedance25_kivo_max_per_day":3,`+
		`"seedance25_kivo_routed_count":3,"seedance25_kivo_count_day":"`+dayKey+`"}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo", strings.NewReader(`{"enabled":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, 0, saved.Seedance25KivoRoutedCount, "重新打开必须归零")
	assert.Equal(t, 3, saved.Seedance25KivoMaxPerDay, "上限是配置项，不许被清零")
}

// 状态快照要带配额与窗口，卡片才能显示「今日已送 x/y」和两个输入框的现值。
func TestDoubaoRouteAdminStateReportsKivoQuota(t *testing.T) {
	withAdminRoutePolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":10,`+
		`"seedance25_kivo_min_seconds":20,"seedance25_kivo_max_seconds":30}`)

	state := doubaoRouteAdminState()

	assert.Equal(t, 10, state["seedance25_kivo_max_per_day"])
	assert.Equal(t, 20, state["seedance25_kivo_min_seconds"])
	assert.Equal(t, 30, state["seedance25_kivo_max_seconds"])
	assert.Equal(t, 0, state["seedance25_kivo_routed_today"])
	assert.Equal(t, false, state["seedance25_kivo_quota_exhausted"])
	assert.NotZero(t, state["seedance25_kivo_quota_reset_at"])
}

// ── 第二个目标 T3-seedance-2.5-flash（2026-12-04）────────────────────────

// 打开 flash 必须关掉豆包那一路（互斥在 setting 层的 With 里保证，
// 这里验的是接口确实走那条构造）。
func TestSetSeedance25KivoAdminFlashTurnsOffDoubao(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_flash_enabled":false}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo", strings.NewReader(`{"flash_enabled":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.True(t, saved.Seedance25KivoFlashEnabled)
	assert.False(t, saved.Seedance25KivoEnabled, "互斥：打开 flash 必须关掉豆包那一路")
}

// 反向：打开豆包那一路必须关掉 flash。
func TestSetSeedance25KivoAdminDoubaoTurnsOffFlash(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"seedance25_kivo_enabled":false,"seedance25_kivo_flash_enabled":true}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo", strings.NewReader(`{"enabled":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.True(t, saved.Seedance25KivoEnabled)
	assert.False(t, saved.Seedance25KivoFlashEnabled, "互斥：打开豆包那一路必须关掉 flash")
}

// flash 那一路的窗口：可单独保存，合法写入、非法 400。
func TestSetSeedance25KivoAdminFlashWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"seedance25_kivo_flash_enabled":true}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo",
		strings.NewReader(`{"flash_min_seconds":5,"flash_max_seconds":8}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, 5, saved.Seedance25KivoFlashMinSeconds)
	assert.Equal(t, 8, saved.Seedance25KivoFlashMaxSeconds)
	assert.True(t, saved.Seedance25KivoFlashEnabled, "只改窗口不许动开关")

	// 非法窗口
	inverted := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(inverted)
	c2.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo",
		strings.NewReader(`{"flash_min_seconds":9,"flash_max_seconds":3}`))
	c2.Request.Header.Set("Content-Type", "application/json")
	setSeedance25KivoAdmin(c2,
		func(seedanceroute_setting.Policy) error { t.Error("非法窗口不许落库"); return nil },
		func(*gin.Context, string, map[string]interface{}) {})
	assert.Equal(t, http.StatusBadRequest, inverted.Code)
}

// 一次请求同时关两路：结果必须两路都关（曾因 With* 从全局克隆而把对方还原成开）。
func TestSetSeedance25KivoAdminDisablesBothTargets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_flash_enabled":false}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo",
		strings.NewReader(`{"enabled":false,"flash_enabled":false}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.False(t, saved.Seedance25KivoEnabled, "豆包那一路必须被关掉")
	assert.False(t, saved.Seedance25KivoFlashEnabled, "flash 那一路必须保持关着")
}

// 同一请求里两个开关都传 true：结果必须是**确定**的一侧，不能两个都开。
//
// 规则：flash 优先（写入口按 flash 最后应用，中间件读侧也先判 flash）——
// 两处顺序一致，运营才会看到「界面显示 flash 开」与「实际走 flash」是同一件事。
func TestSetSeedance25KivoAdminBothTruePicksFlash(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withAdminRoutePolicy(t, `{"seedance25_kivo_enabled":false,"seedance25_kivo_flash_enabled":false}`)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/seedance25-kivo",
		strings.NewReader(`{"flash_enabled":true,"enabled":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	setSeedance25KivoAdmin(c,
		func(policy seedanceroute_setting.Policy) error { saved = policy; return nil },
		func(*gin.Context, string, map[string]interface{}) {})

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.True(t, saved.Seedance25KivoFlashEnabled, "两个都开时必须落 flash（与读侧同序）")
	assert.False(t, saved.Seedance25KivoEnabled, "豆包那一路必须被关掉")
}
