package service

// kivo 改派每日条数计数的测试（2026-12-04 用户需求）。
//
// 锁四件事：
//  1. 没配上限 = 零开销（不写库、不加计数）；
//  2. 每受理一条 +1，跨周期自动从 1 重新开始；
//  3. 满额后不再递增（计数器不出现 11/10），且返回「已满」；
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

// kivoPolicyJSON 拼一份带 kivo 配额字段的路由策略 JSON。
func kivoPolicyJSON(maxPerDay, routed int, dayKey string) string {
	return `{"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":` +
		strconv.Itoa(maxPerDay) + `,"seedance25_kivo_routed_count":` + strconv.Itoa(routed) +
		`,"seedance25_kivo_count_day":"` + dayKey + `"}`
}

// 不限条数时零开销：不写库、不计数。
func TestObserveKivoSeedance25Accepted_UnlimitedIsNoop(t *testing.T) {
	withRoutePolicy(t, `{"seedance25_kivo_enabled":true}`)

	writes := 0
	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(string, string) error {
		writes++
		return nil
	}
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	assert.False(t, ObserveKivoSeedance25Accepted())
	assert.Equal(t, 0, writes, "不限条数时不许写库")
}

// 受理一条 +1；到上限时返回 true（调用方据此打日志）。
func TestObserveKivoSeedance25Accepted_CountsUntilFull(t *testing.T) {
	dayKey := seedanceroute_setting.KivoSeedance25QuotaDayKey(time.Now().Unix())
	withRoutePolicy(t, kivoPolicyJSON(2, 0, dayKey))

	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(_, value string) error {
		return seedanceroute_setting.UpdateFromJSONString(value)
	}
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	assert.False(t, ObserveKivoSeedance25Accepted(), "第 1 条后还没满")
	assert.Equal(t, 1, seedanceroute_setting.KivoSeedance25RoutedToday(time.Now().Unix()))

	assert.True(t, ObserveKivoSeedance25Accepted(), "第 2 条把额度用满")
	assert.Equal(t, 2, seedanceroute_setting.KivoSeedance25RoutedToday(time.Now().Unix()))

	// 已满后不再递增：计数不许出现 3/2。
	assert.True(t, ObserveKivoSeedance25Accepted(), "已满时仍返回「已满」")
	assert.Equal(t, 2, seedanceroute_setting.KivoSeedance25RoutedToday(time.Now().Unix()),
		"满额后不许继续递增")
}

// 跨周期：新周期从 1 开始（旧计数自动作废，不需要清零任务）。
func TestObserveKivoSeedance25Accepted_RollsOverNewCycle(t *testing.T) {
	withRoutePolicy(t, kivoPolicyJSON(5, 5, "2000-01-01"))

	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(_, value string) error {
		return seedanceroute_setting.UpdateFromJSONString(value)
	}
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	assert.False(t, ObserveKivoSeedance25Accepted(), "新周期第 1 条，不该判满")
	now := time.Now().Unix()
	assert.Equal(t, 1, seedanceroute_setting.KivoSeedance25RoutedToday(now))
	assert.Equal(t, seedanceroute_setting.KivoSeedance25QuotaDayKey(now),
		seedanceroute_setting.Get().Seedance25KivoCountDay)
}

// 落库失败不许 panic：任务已经受理、豆包额度已经花出去，
// 计数只是台账，下一条受理还会再试。
func TestObserveKivoSeedance25Accepted_SurvivesPersistError(t *testing.T) {
	dayKey := seedanceroute_setting.KivoSeedance25QuotaDayKey(time.Now().Unix())
	withRoutePolicy(t, kivoPolicyJSON(3, 0, dayKey))

	previous := updateRoutePolicyOption
	updateRoutePolicyOption = func(string, string) error { return errors.New("db is down") }
	t.Cleanup(func() { updateRoutePolicyOption = previous })

	require.NotPanics(t, func() {
		assert.False(t, ObserveKivoSeedance25Accepted(), "写库失败时不该报告「已满」")
	})
}
