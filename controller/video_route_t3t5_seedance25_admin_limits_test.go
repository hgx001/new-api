package controller

// T3-flash / T5 改派的条件（每日条数 + 时长窗口）管理端测试（2026-12-06）。
//
// 锁四件事：
//  1. 只传条件字段 = 只改配置、不动开关（卡片上两个保存按钮互不覆盖）；
//  2. 打开开关 = 新的一批额度（本周期计数归零），否则今天接满后重新打开也送不出去；
//  3. 非法输入（负数、min > max）必须 400，且不能把半截配置落库；
//  4. 状态快照要带齐条件字段（卡片靠它渲染输入框与「今日已送 x/y」）。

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

// postT3T5Seedance25 发一次管理端请求，返回保存下来的策略与状态码。
func postT3T5Seedance25(
	t *testing.T,
	body string,
) (saved seedanceroute_setting.Policy, recorded bool, recorder *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder = httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/video-route/policy/t3t5-seedance25", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	setT3T5Seedance25Admin(c,
		func(policy seedanceroute_setting.Policy) error {
			saved = policy
			recorded = true
			return nil
		},
		func(*gin.Context, string, map[string]interface{}) {})
	return saved, recorded, recorder
}

// 只传条件 = 只改配置，不许顺手把开关拨到 false。
//
// 卡片上「条件保存」与「去向切换」是两个请求：若条件保存也改开关，
// 运营改个限额就会把正在跑的改派停掉。
func TestT3T5Seedance25LimitsOnlyDoesNotTouchSwitch(t *testing.T) {
	withAdminRoutePolicy(t, `{"enabled":false,"t3t5_seedance25_enabled":true}`)

	saved, recorded, recorder := postT3T5Seedance25(t, `{"max_per_day":15,"min_seconds":25}`)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, recorded)
	assert.True(t, saved.T3T5Seedance25Enabled, "只改条件时开关必须保持原值")
	assert.Equal(t, 15, saved.T3T5Seedance25MaxPerDay)
	assert.Equal(t, 25, saved.T3T5Seedance25MinSeconds)
	assert.Equal(t, 0, saved.T3T5Seedance25MaxSeconds, "没传的一侧不许被清成别的值")
}

// 打开开关 = 新的一批额度：本周期计数必须归零。
func TestT3T5Seedance25EnablingResetsDailyCount(t *testing.T) {
	today := seedanceroute_setting.T3T5Seedance25QuotaDayKey(time.Now().Unix())
	withAdminRoutePolicy(t, `{"enabled":false,"t3t5_seedance25_max_per_day":15,`+
		`"t3t5_seedance25_routed_count":15,"t3t5_seedance25_count_day":"`+today+`"}`)

	saved, recorded, recorder := postT3T5Seedance25(t, `{"enabled":true}`)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, recorded)
	assert.True(t, saved.T3T5Seedance25Enabled)
	assert.Equal(t, 0, saved.T3T5Seedance25RoutedCount, "重新打开时必须归零，否则今天一单都送不出去")
	assert.Equal(t, 15, saved.T3T5Seedance25MaxPerDay,
		"上限是配置不是本周期状态，重开不许把它清掉")
}

// 关闭开关不许清计数：那会让「今天已经送了几条」的台账凭空消失。
func TestT3T5Seedance25DisablingKeepsCount(t *testing.T) {
	today := seedanceroute_setting.T3T5Seedance25QuotaDayKey(time.Now().Unix())
	withAdminRoutePolicy(t, `{"enabled":false,"t3t5_seedance25_enabled":true,`+
		`"t3t5_seedance25_max_per_day":15,"t3t5_seedance25_routed_count":7,`+
		`"t3t5_seedance25_count_day":"`+today+`"}`)

	saved, recorded, recorder := postT3T5Seedance25(t, `{"enabled":false}`)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, recorded)
	assert.False(t, saved.T3T5Seedance25Enabled)
	assert.Equal(t, 7, saved.T3T5Seedance25RoutedCount, "关闭不等于清台账")
}

// min > max 必须 400，且不能落库半截配置。
func TestT3T5Seedance25RejectsInvertedWindow(t *testing.T) {
	withAdminRoutePolicy(t, `{"enabled":false}`)

	_, recorded, recorder := postT3T5Seedance25(t, `{"min_seconds":20,"max_seconds":10}`)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.False(t, recorded, "非法组合不许落库")
	assert.Contains(t, recorder.Body.String(), "min_seconds")
}

// 负数一律 400：配额/窗口都是「不配 = 不限」，负值没有第三种含义。
func TestT3T5Seedance25RejectsNegativeValues(t *testing.T) {
	cases := []string{
		`{"max_per_day":-1}`,
		`{"min_seconds":-5}`,
		`{"max_seconds":-5}`,
	}
	for _, body := range cases {
		t.Run(body, func(t *testing.T) {
			withAdminRoutePolicy(t, `{"enabled":false}`)
			_, recorded, recorder := postT3T5Seedance25(t, body)
			assert.Equal(t, http.StatusBadRequest, recorder.Code, body)
			assert.False(t, recorded, body)
		})
	}
}

// 空请求体（一个字段都没传）必须 400：否则会落库一份「什么都没改」的策略。
func TestT3T5Seedance25RejectsEmptyRequest(t *testing.T) {
	withAdminRoutePolicy(t, `{"enabled":false}`)

	_, recorded, recorder := postT3T5Seedance25(t, `{}`)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.False(t, recorded)
}

// 状态快照要带齐条件字段：前端卡片靠它渲染输入框与「今日已送 x/y」。
func TestDoubaoRouteAdminStateReportsT3T5Limits(t *testing.T) {
	today := seedanceroute_setting.T3T5Seedance25QuotaDayKey(time.Now().Unix())
	withAdminRoutePolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],`+
		`"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":15,`+
		`"t3t5_seedance25_min_seconds":25,"t3t5_seedance25_max_seconds":30,`+
		`"t3t5_seedance25_routed_count":3,"t3t5_seedance25_count_day":"`+today+`"}`)

	state := doubaoRouteAdminState()

	assert.Equal(t, 15, state["t3t5_seedance25_max_per_day"])
	assert.Equal(t, 3, state["t3t5_seedance25_routed_today"])
	assert.Equal(t, 12, state["t3t5_seedance25_quota_remaining"])
	assert.Equal(t, false, state["t3t5_seedance25_quota_exhausted"])
	assert.Equal(t, 25, state["t3t5_seedance25_min_seconds"])
	assert.Equal(t, 30, state["t3t5_seedance25_max_seconds"])
	assert.Equal(t, today, state["t3t5_seedance25_count_day"])
	assert.NotZero(t, state["t3t5_seedance25_quota_reset_at"])
}
