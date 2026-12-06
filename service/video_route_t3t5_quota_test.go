package service

// T3-flash / T5 改派每日条数计数的测试（2026-12-06 用户需求）。
//
// 与 kivo 那份同构、各算各的额度。锁四件事：
//  1. 没配上限 = 零开销（不写库、不加计数）；
//  2. 每受理一条 +1，跨周期自动从 1 重新开始；
//  3. 满额后不再递增（计数器不出现 16/15），且返回「已满」；
//  4. 落库失败不 panic、不改全局（下一条会再试）。

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// t3t5PolicyJSON 拼一份带 T3/T5 配额字段的路由策略 JSON。
func t3t5PolicyJSON(maxPerDay, routed int, dayKey string) string {
	return `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":` +
		strconv.Itoa(maxPerDay) + `,"t3t5_seedance25_routed_count":` + strconv.Itoa(routed) +
		`,"t3t5_seedance25_count_day":"` + dayKey + `"}`
}

// 不限条数时零开销：不写库、不计数。
func TestObserveT3T5Seedance25Accepted_UnlimitedIsNoop(t *testing.T) {
	withRoutePolicy(t, `{"t3t5_seedance25_enabled":true}`)

	writes := 0
	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(string, string) error {
		writes++
		return nil
	}
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	assert.False(t, ObserveT3T5Seedance25Accepted())
	assert.Equal(t, 0, writes, "不限条数时不许写库")
}

// 受理一条 +1；到上限时返回 true（调用方据此打日志）。
func TestObserveT3T5Seedance25Accepted_CountsUntilFull(t *testing.T) {
	dayKey := seedanceroute_setting.T3T5Seedance25QuotaDayKey(time.Now().Unix())
	withRoutePolicy(t, t3t5PolicyJSON(2, 0, dayKey))

	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(_, value string) error {
		return seedanceroute_setting.UpdateFromJSONString(value)
	}
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	assert.False(t, ObserveT3T5Seedance25Accepted(), "第 1 条后还没满")
	assert.Equal(t, 1, seedanceroute_setting.T3T5Seedance25RoutedToday(time.Now().Unix()))

	assert.True(t, ObserveT3T5Seedance25Accepted(), "第 2 条把额度用满")
	assert.Equal(t, 2, seedanceroute_setting.T3T5Seedance25RoutedToday(time.Now().Unix()))

	// 已满后不再递增：计数不许出现 3/2。
	assert.True(t, ObserveT3T5Seedance25Accepted(), "已满时仍返回「已满」")
	assert.Equal(t, 2, seedanceroute_setting.T3T5Seedance25RoutedToday(time.Now().Unix()),
		"满额后不许继续递增")
}

// 跨周期：新周期从 1 开始（旧计数自动作废，不需要清零任务）。
func TestObserveT3T5Seedance25Accepted_RollsOverNewCycle(t *testing.T) {
	withRoutePolicy(t, t3t5PolicyJSON(5, 5, "2000-01-01"))

	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(_, value string) error {
		return seedanceroute_setting.UpdateFromJSONString(value)
	}
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	assert.False(t, ObserveT3T5Seedance25Accepted(), "新周期第 1 条，不该判满")
	now := time.Now().Unix()
	assert.Equal(t, 1, seedanceroute_setting.T3T5Seedance25RoutedToday(now))
	assert.Equal(t, seedanceroute_setting.T3T5Seedance25QuotaDayKey(now),
		seedanceroute_setting.Get().T3T5Seedance25CountDay)
}

// 落库失败不许 panic：任务已经受理、豆包额度已经花出去，
// 计数只是台账，下一条受理还会再试。
func TestObserveT3T5Seedance25Accepted_SurvivesPersistError(t *testing.T) {
	dayKey := seedanceroute_setting.T3T5Seedance25QuotaDayKey(time.Now().Unix())
	withRoutePolicy(t, t3t5PolicyJSON(3, 0, dayKey))

	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(string, string) error { return errors.New("db is down") }
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	require.NotPanics(t, func() {
		assert.False(t, ObserveT3T5Seedance25Accepted(), "写库失败时不该报告「已满」")
	})
}

// 两个商品的计数互不推进：T3/T5 的受理不许改动 kivo 的计数。
func TestObserveT3T5Seedance25Accepted_DoesNotTouchKivoCount(t *testing.T) {
	t3t5Day := seedanceroute_setting.T3T5Seedance25QuotaDayKey(time.Now().Unix())
	kivoDay := seedanceroute_setting.KivoSeedance25QuotaDayKey(time.Now().Unix())
	withRoutePolicy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":5,`+
		`"t3t5_seedance25_routed_count":0,"t3t5_seedance25_count_day":"`+t3t5Day+`",`+
		`"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":5,`+
		`"seedance25_kivo_routed_count":0,"seedance25_kivo_count_day":"`+kivoDay+`"}`)

	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(_, value string) error {
		return seedanceroute_setting.UpdateFromJSONString(value)
	}
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	ObserveT3T5Seedance25Accepted()

	now := time.Now().Unix()
	assert.Equal(t, 1, seedanceroute_setting.T3T5Seedance25RoutedToday(now))
	assert.Equal(t, 0, seedanceroute_setting.KivoSeedance25RoutedToday(now),
		"T3/T5 的受理不许推进 kivo 的每日额度")
}
