package seedanceroute_setting

// T3-flash / T5 改派的「每日条数 + 时长窗口」（2026-12-06 用户需求）。
//
// 用户原话：「我想把 t3 和 seedance-2.5-kivo 都路由到豆包的模型，并且可以选择
// 条件」—— kivo 那组条件在 2026-12-04 已经做过（kivo_seedance25_test.go），
// 本文件锁 T3-flash/T5 这一组：
//
//  1. 没配上限 = 不限，永远不判耗尽（默认状态不许改变线上行为）；
//  2. 配了上限就按本周期计数判耗尽，跨周期自动归零且**不写库**；
//  3. 递增不超上限（并发时多写只会顶到上限，不会超出运营给的额度）；
//  4. 时长窗口是闭区间，0 = 该侧不限，min > max 的脏配置一律全挡；
//  5. 与 kivo 那组**互不影响**（两个商品的成本曲线不同，不许互相偷额度）。

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// applyT3T5Policy 把一份完整策略落进全局（用例内的落库替身）。
func applyT3T5Policy(t *testing.T, p Policy) {
	t.Helper()
	raw, err := common.Marshal(p)
	require.NoError(t, err)
	require.NoError(t, UpdateFromJSONString(string(raw)))
}

func TestT3T5QuotaDefaultsUnlimited(t *testing.T) {
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true}`)
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, beijingZone).Unix()

	assert.False(t, T3T5Seedance25QuotaExhausted(now), "没配上限时必须永远不耗尽")
	assert.Equal(t, 0, T3T5Seedance25QuotaRemaining(now), "不限时 remaining 返回 0")
}

func TestT3T5QuotaCountsWithinCycle(t *testing.T) {
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":2}`)
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, beijingZone).Unix()

	applyT3T5Policy(t, WithT3T5Seedance25RoutedIncrement(now))
	assert.Equal(t, 1, T3T5Seedance25RoutedToday(now))
	assert.False(t, T3T5Seedance25QuotaExhausted(now))
	assert.Equal(t, 1, T3T5Seedance25QuotaRemaining(now))

	applyT3T5Policy(t, WithT3T5Seedance25RoutedIncrement(now))
	assert.Equal(t, 2, T3T5Seedance25RoutedToday(now))
	assert.True(t, T3T5Seedance25QuotaExhausted(now), "接满 2 条后必须判耗尽")
	assert.Equal(t, 0, T3T5Seedance25QuotaRemaining(now))
}

// 计数不许越过上限：并发下两个请求同时读到「已送 1」（上限 2），各写 2 ——
// 实际送了 3 单。这里锁死「写回值永远 <= 上限」。
func TestT3T5QuotaIncrementNeverExceedsMax(t *testing.T) {
	dayKey := T3T5Seedance25QuotaDayKey(time.Date(2026, 12, 6, 15, 0, 0, 0, beijingZone).Unix())
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":2,`+
		`"t3t5_seedance25_routed_count":2,"t3t5_seedance25_count_day":"`+dayKey+`"}`)
	now := time.Date(2026, 12, 6, 16, 0, 0, 0, beijingZone).Unix()

	incremented := WithT3T5Seedance25RoutedIncrement(now)
	assert.Equal(t, 2, incremented.T3T5Seedance25RoutedCount,
		"已满时递增必须顶在上限，不许 3")
}

// 跨周期：计数按 0 算，且必须**不改配置**（读路径不许有副作用）。
func TestT3T5QuotaResetsAcrossCycleWithoutWriting(t *testing.T) {
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":1,`+
		`"t3t5_seedance25_routed_count":5,"t3t5_seedance25_count_day":"2026-12-05"}`)
	nextDay := time.Date(2026, 12, 6, 12, 0, 0, 0, beijingZone).Unix()

	assert.Equal(t, 0, T3T5Seedance25RoutedToday(nextDay), "跨周期后计数按 0 算")
	assert.False(t, T3T5Seedance25QuotaExhausted(nextDay), "新周期重新有额度")

	incremented := WithT3T5Seedance25RoutedIncrement(nextDay)
	assert.Equal(t, 1, incremented.T3T5Seedance25RoutedCount)
	assert.Equal(t, "2026-12-06", incremented.T3T5Seedance25CountDay)
}

// 2 点分界线：01:59 属于前一天，02:00 属于当天（与豆包额度重置同点）。
func TestT3T5QuotaDayKeyUsesBeijing2AM(t *testing.T) {
	before := time.Date(2026, 12, 6, 1, 59, 0, 0, beijingZone).Unix()
	after := time.Date(2026, 12, 6, 2, 0, 0, 0, beijingZone).Unix()

	assert.Equal(t, "2026-12-05", T3T5Seedance25QuotaDayKey(before),
		"凌晨 2 点前仍是上一周期")
	assert.Equal(t, "2026-12-06", T3T5Seedance25QuotaDayKey(after),
		"2 点整进入新周期")
}

// 时长窗口：闭区间、0 = 该侧不限、min > max 一律全挡。
func TestT3T5SecondsWindow(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		seconds int
		want    bool
	}{
		{"都没配 = 不限", `{}`, 5, true},
		{"只配下限 20：19 秒不改派", `{"t3t5_seedance25_min_seconds":20}`, 19, false},
		{"只配下限 20：20 秒改派（闭区间）", `{"t3t5_seedance25_min_seconds":20}`, 20, true},
		{"只配下限 20：30 秒改派", `{"t3t5_seedance25_min_seconds":20}`, 30, true},
		{"只配上限 10：10 秒改派（闭区间）", `{"t3t5_seedance25_max_seconds":10}`, 10, true},
		{"只配上限 10：11 秒不改派", `{"t3t5_seedance25_max_seconds":10}`, 11, false},
		{"上下限都有：窗口内", `{"t3t5_seedance25_min_seconds":5,"t3t5_seedance25_max_seconds":10}`, 7, true},
		{"上下限都有：窗口外", `{"t3t5_seedance25_min_seconds":5,"t3t5_seedance25_max_seconds":10}`, 11, false},
		{"脏配置 min>max：一律全挡", `{"t3t5_seedance25_min_seconds":20,"t3t5_seedance25_max_seconds":10}`, 15, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withT3T5Policy(t, tc.payload)
			assert.Equal(t, tc.want, T3T5Seedance25SecondsAllowed(tc.seconds), tc.name)
		})
	}
}

// min > max 的提交必须被拒，且拒的时候不能交回一份已经写坏的策略。
func TestMergeT3T5SecondsWindowRejectsInverted(t *testing.T) {
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true}`)
	base := Get()

	min, max := 20, 10
	out, ok := MergeT3T5SecondsWindow(base, &min, &max)
	assert.False(t, ok, "min > max 必须被拒")
	assert.Equal(t, 0, out.T3T5Seedance25MinSeconds, "拒绝时必须原样返回 base")
	assert.Equal(t, 0, out.T3T5Seedance25MaxSeconds)

	min, max = 10, 20
	out, ok = MergeT3T5SecondsWindow(base, &min, &max)
	require.True(t, ok)
	assert.Equal(t, 10, out.T3T5Seedance25MinSeconds)
	assert.Equal(t, 20, out.T3T5Seedance25MaxSeconds)
}

// 只改一侧时另一侧必须保留（卡片上两个输入框分开保存）。
func TestMergeT3T5SecondsWindowKeepsOtherSide(t *testing.T) {
	withT3T5Policy(t, `{"t3t5_seedance25_min_seconds":5,"t3t5_seedance25_max_seconds":25}`)
	base := Get()

	min := 8
	out, ok := MergeT3T5SecondsWindow(base, &min, nil)
	require.True(t, ok)
	assert.Equal(t, 8, out.T3T5Seedance25MinSeconds)
	assert.Equal(t, 25, out.T3T5Seedance25MaxSeconds, "没传上限时不许清掉已有值")
}

// 两个商品的配额互不偷额度：kivo 满了不许连坐 T3-flash/T5。
func TestT3T5QuotaIndependentFromKivo(t *testing.T) {
	kivoDay := KivoSeedance25QuotaDayKey(time.Date(2026, 12, 6, 15, 0, 0, 0, beijingZone).Unix())
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":3,`+
		`"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":1,`+
		`"seedance25_kivo_routed_count":1,"seedance25_kivo_count_day":"`+kivoDay+`"}`)
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, beijingZone).Unix()

	assert.True(t, KivoSeedance25QuotaExhausted(now), "kivo 那一路已经满了")
	assert.False(t, T3T5Seedance25QuotaExhausted(now), "T3/T5 不许被 kivo 的满额连坐")
	assert.Equal(t, 0, T3T5Seedance25RoutedToday(now))
	assert.Equal(t, 3, T3T5Seedance25QuotaRemaining(now))
}
