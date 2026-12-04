package seedanceroute_setting

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 「seedance-2.5-kivo → seedance-2-5」开关的设置层测试（2026-12-04）。
//
// 本文件锁四件事：
//  1. 旧 option JSON 没有这个字段时默认关闭（升级当天流量逐字节不变）；
//  2. With 只改本字段：不许连带改 t3t5、豆包闸门等其它开关；
//  3. JSON 往返（落库 → 重启 → 再解析）开关不丢；
//  4. 源模型只认精确的 seedance-2.5-kivo，不误伤同渠道的 seedance2.5-特惠。

// withKivoPolicy 把策略临时替换成 payload，用例结束恢复原样。
//
// 全局策略是 process-wide 的，每个用例都必须显式恢复，否则会污染同包其它用例。
func withKivoPolicy(t *testing.T, payload string) {
	t.Helper()
	previous := MarshalJSONString()
	require.NoError(t, UpdateFromJSONString(payload))
	t.Cleanup(func() {
		_ = UpdateFromJSONString(previous)
	})
}

// applyKivoPolicy 把一份完整策略落进全局（用例内的落库替身）。
//
// 不能用 setting_test.go 的 MarshalJSONStringOf：那是给另一组用例手搓的
// 最小 JSON，只含 enabled/source_model 等几个字段，本文件新增的配额字段
// 会被它整个丢掉（表现是「刚 +1 完读回来还是 0」）。
func applyKivoPolicy(t *testing.T, p Policy) {
	t.Helper()
	raw, err := common.Marshal(p)
	require.NoError(t, err)
	require.NoError(t, UpdateFromJSONString(string(raw)))
}

func TestKivoSeedance25DefaultsOff(t *testing.T) {
	withKivoPolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"]}`)

	assert.False(t, IsKivoSeedance25Enabled(),
		"没配这个字段时必须默认关闭，升级当天流量逐字节不变")
}

// With 只改本字段：kivo 是另一个商品（有赞 Wan3 渠道 17），
// 打开/关闭它都不许动 T3/T5 开关或豆包链路闸门。
func TestWithKivoSeedance25EnabledOnlyTouchesOwnField(t *testing.T) {
	withKivoPolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],`+
		`"target_model":"seedance-2-5","t3t5_seedance25_enabled":true,`+
		`"doubao_link_max_tasks":3}`)

	enabled := WithKivoSeedance25Enabled(true)
	assert.True(t, enabled.Seedance25KivoEnabled)
	assert.True(t, enabled.T3T5Seedance25Enabled,
		"打开 kivo 开关不能顺手关掉 T3/T5 开关（不同商品不互斥）")
	assert.Equal(t, 3, enabled.DoubaoLinkMaxTasks, "不许改动豆包接单额度")
	assert.Equal(t, []string{"seedance2.5-特惠"}, enabled.SourceModels)
	assert.NotZero(t, enabled.UpdatedAt)

	disabled := WithKivoSeedance25Enabled(false)
	assert.False(t, disabled.Seedance25KivoEnabled)
	assert.True(t, disabled.T3T5Seedance25Enabled)
}

// 反向：t3t5 的 With 也不能顺手改到 kivo。
func TestWithT3T5Seedance25DoesNotTouchKivo(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_enabled":true}`)

	policy := WithT3T5Seedance25Enabled(true)

	assert.True(t, policy.T3T5Seedance25Enabled)
	assert.True(t, policy.Seedance25KivoEnabled, "两个开关互不影响")
}

// JSON 往返：写进 option 的字段必须能原样读回来（落库 → 重启 → 再解析）。
func TestKivoSeedance25JSONRoundTrip(t *testing.T) {
	withKivoPolicy(t, `{"enabled":false,"seedance25_kivo_enabled":true}`)
	require.True(t, IsKivoSeedance25Enabled())

	encoded := MarshalJSONString()
	assert.Contains(t, encoded, `"seedance25_kivo_enabled":true`)

	require.NoError(t, UpdateFromJSONString(encoded))
	assert.True(t, IsKivoSeedance25Enabled(), "往返后开关不能丢")

	// 关闭 → 序列化（omitempty 会省略）→ 再解析：仍然是关闭。
	require.NoError(t, UpdateFromJSONString(MarshalJSONStringOf(WithKivoSeedance25Enabled(false))))
	assert.False(t, IsKivoSeedance25Enabled())
}

// 源模型只认精确的 seedance-2.5-kivo：同一渠道（有赞 ch17）上还挂着
// seedance2.5-特惠（促销族母本），用前缀/包含匹配会把促销族流量一起换走。
func TestIsKivoSeedance25SourceModel(t *testing.T) {
	for _, name := range []string{KivoSeedance25Model, " seedance-2.5-kivo "} {
		assert.True(t, IsKivoSeedance25SourceModel(name), name)
	}
	for _, name := range []string{
		"",
		"seedance-2.5",
		"seedance-2.5-kivo-pro",
		"seedance2.5-特惠",
		T3T5TargetModel,
	} {
		assert.False(t, IsKivoSeedance25SourceModel(name), name)
	}

	assert.Equal(t, []string{"seedance-2.5-kivo"}, KivoSeedance25SourceModels())
	// 目标与 T3/T5 是同一条货源：刻意共用同一个常量，不让两份字面量各写一遍。
	assert.Equal(t, T3T5TargetModel, KivoSeedance25TargetModel)
}

// ── 每日配额（2026-12-04 用户需求：「一天只能路由 10 条」）──────────────
//
// 计数周期按北京时间**凌晨 2 点**滚动（与豆包额度重置点同口径）。
// 这里锁死四件事：
//  1. 没配上限 = 不限，永远不判耗尽（默认状态不许改变线上行为）；
//  2. 配了上限就按本周期计数判耗尽，跨周期自动归零且**不写库**；
//  3. 递增不超上限（并发时多写只会顶到上限，不会超出运营给的额度）;
//  4. 2 点分界线两侧属于不同周期。

func TestKivoQuotaDefaultsUnlimited(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_enabled":true}`)
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, beijingZone).Unix()

	assert.False(t, KivoSeedance25QuotaExhausted(now), "没配上限时必须永远不耗尽")
	assert.Equal(t, 0, KivoSeedance25QuotaRemaining(now), "不限时 remaining 返回 0")
}

func TestKivoQuotaCountsWithinCycle(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":2}`)
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, beijingZone).Unix()

	applyKivoPolicy(t, WithKivoSeedance25RoutedIncrement(now))
	assert.Equal(t, 1, KivoSeedance25RoutedToday(now))
	assert.False(t, KivoSeedance25QuotaExhausted(now))
	assert.Equal(t, 1, KivoSeedance25QuotaRemaining(now))

	applyKivoPolicy(t, WithKivoSeedance25RoutedIncrement(now))
	assert.Equal(t, 2, KivoSeedance25RoutedToday(now))
	assert.True(t, KivoSeedance25QuotaExhausted(now), "接满 2 条后必须判耗尽")
	assert.Equal(t, 0, KivoSeedance25QuotaRemaining(now))
}

// 计数不许越过上限：并发场景下两个请求可能同时读到「已送 1」（上限 2），
// 各写 2 —— 实际送了 3 单。这里锁死「写回值永远 <= 上限」。
func TestKivoQuotaIncrementNeverExceedsMax(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":2,`+
		`"seedance25_kivo_routed_count":2,"seedance25_kivo_count_day":"`+
		KivoSeedance25QuotaDayKey(time.Date(2026, 12, 4, 15, 0, 0, 0, beijingZone).Unix())+`"}`)
	now := time.Date(2026, 12, 4, 16, 0, 0, 0, beijingZone).Unix()

	incremented := WithKivoSeedance25RoutedIncrement(now)
	assert.Equal(t, 2, incremented.Seedance25KivoRoutedCount, "已满时递增必须顶在上限，不许 3")
}

// 跨周期：计数按 0 算，且必须**不改配置**（读路径不许有副作用）。
func TestKivoQuotaResetsAcrossCycleWithoutWriting(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":1,`+
		`"seedance25_kivo_routed_count":5,"seedance25_kivo_count_day":"2026-12-03"}`)
	nextDay := time.Date(2026, 12, 4, 12, 0, 0, 0, beijingZone).Unix()

	assert.Equal(t, 0, KivoSeedance25RoutedToday(nextDay), "跨周期后计数按 0 算")
	assert.False(t, KivoSeedance25QuotaExhausted(nextDay), "新周期重新有额度")

	incremented := WithKivoSeedance25RoutedIncrement(nextDay)
	assert.Equal(t, 1, incremented.Seedance25KivoRoutedCount)
	assert.Equal(t, "2026-12-04", incremented.Seedance25KivoCountDay)
}

// 2 点分界线：01:59 属于前一天，02:00 属于当天。
func TestKivoQuotaDayKeyUsesBeijing2AM(t *testing.T) {
	before := time.Date(2026, 12, 5, 1, 59, 0, 0, beijingZone).Unix()
	after := time.Date(2026, 12, 5, 2, 0, 0, 0, beijingZone).Unix()

	assert.Equal(t, "2026-12-04", KivoSeedance25QuotaDayKey(before),
		"凌晨 2 点前仍是上一周期")
	assert.Equal(t, "2026-12-05", KivoSeedance25QuotaDayKey(after),
		"2 点整进入新周期")
}

// ── 时长窗口（2026-12-04 用户需求：「选择大于 20 秒的路由」）────────────

func TestKivoSecondsWindow(t *testing.T) {
	cases := []struct {
		name       string
		payload    string
		seconds    int
		want       bool
		wantReason string
	}{
		{"都没配 = 不限", `{}`, 5, true, "0/0 表示两侧都不限"},
		{"只配下限 20：19 秒不改派", `{"seedance25_kivo_min_seconds":20}`, 19, false, ""},
		{"只配下限 20：20 秒改派（闭区间）", `{"seedance25_kivo_min_seconds":20}`, 20, true, ""},
		{"只配下限 20：30 秒改派", `{"seedance25_kivo_min_seconds":20}`, 30, true, ""},
		{"只配上限 10：11 秒不改派", `{"seedance25_kivo_max_seconds":10}`, 11, false, ""},
		{"只配上限 10：10 秒改派", `{"seedance25_kivo_max_seconds":10}`, 10, true, ""},
		{"窗口 8-20：7 秒不改派", `{"seedance25_kivo_min_seconds":8,"seedance25_kivo_max_seconds":20}`, 7, false, ""},
		{"窗口 8-20：8 秒改派", `{"seedance25_kivo_min_seconds":8,"seedance25_kivo_max_seconds":20}`, 8, true, ""},
		{"窗口 8-20：20 秒改派", `{"seedance25_kivo_min_seconds":8,"seedance25_kivo_max_seconds":20}`, 20, true, ""},
		{"窗口 8-20：21 秒不改派", `{"seedance25_kivo_min_seconds":8,"seedance25_kivo_max_seconds":20}`, 21, false, ""},
		// 配置被 SQL 手改成非法组合时必须全挡：宁可走原链路，也不按说不清的窗口乱送。
		{"下限大于上限 = 全挡", `{"seedance25_kivo_min_seconds":20,"seedance25_kivo_max_seconds":10}`, 15, false,
			"非法组合返回 false"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withKivoPolicy(t, tc.payload)
			assert.Equal(t, tc.want, KivoSeedance25SecondsAllowed(tc.seconds), tc.wantReason)
		})
	}
}

// Merge 构造时长窗口：非法组合不许落库（否则线上变成「一条都不改派」）。
func TestMergeKivoSecondsWindowRejectsInvalid(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_min_seconds":5,"seedance25_kivo_max_seconds":30}`)

	base := Get()
	rejected, ok := MergeKivoSecondsWindow(base, intPtr(20), intPtr(10))
	assert.False(t, ok, "min > max 必须被拒绝")
	assert.Equal(t, 5, rejected.Seedance25KivoMinSeconds, "拒绝时不得改动原值")
	assert.Equal(t, 30, rejected.Seedance25KivoMaxSeconds, "拒绝时不得改动原值")

	accepted, ok := MergeKivoSecondsWindow(base, intPtr(10), intPtr(20))
	assert.True(t, ok)
	assert.Equal(t, 10, accepted.Seedance25KivoMinSeconds)
	assert.Equal(t, 20, accepted.Seedance25KivoMaxSeconds)

	// nil = 这次不动它：只改下限时上限保持不变。
	onlyMin, ok := MergeKivoSecondsWindow(base, intPtr(8), nil)
	assert.True(t, ok)
	assert.Equal(t, 8, onlyMin.Seedance25KivoMinSeconds)
	assert.Equal(t, 30, onlyMin.Seedance25KivoMaxSeconds, "没传的一侧必须保持原值")

	negative, ok := MergeKivoSecondsWindow(base, intPtr(-3), intPtr(-1))
	assert.True(t, ok)
	assert.Equal(t, 0, negative.Seedance25KivoMinSeconds, "负数归一成不限")
	assert.Equal(t, 0, negative.Seedance25KivoMaxSeconds)
}

func intPtr(v int) *int { return &v }

// ── 第二个目标：T3-seedance-2.5-flash（2026-12-04 用户需求）───────────────
//
// 用户原话：「kivo 路由到 T3-seedance-2.5-flash 这个开关也做一下手动控制和
// 豆包互斥，开这个就关闭豆包，然后也可以配置多少秒时长才路由的选项。」

// 互斥：打开 flash 必须关掉豆包那一路；反向亦然。
func TestKivoFlashAndDoubaoAreMutuallyExclusive(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_enabled":true,"seedance25_kivo_flash_enabled":false}`)

	flashOn := WithKivoSeedance25FlashEnabled(true)
	assert.True(t, flashOn.Seedance25KivoFlashEnabled)
	assert.False(t, flashOn.Seedance25KivoEnabled, "打开 flash 必须关掉豆包那一路")

	doubaoOn := WithKivoSeedance25Enabled(true)
	assert.True(t, doubaoOn.Seedance25KivoEnabled)
	assert.False(t, doubaoOn.Seedance25KivoFlashEnabled, "打开豆包那一路必须关掉 flash")
}

// 默认关闭：旧 option JSON 里没有这两个字段，解析后都是 false。
func TestKivoFlashDefaultsOff(t *testing.T) {
	withKivoPolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"]}`)

	assert.False(t, IsKivoSeedance25FlashEnabled(), "没配这个字段时必须默认关闭")
	assert.Equal(t, 0, KivoSeedance25FlashMinSeconds())
	assert.Equal(t, 0, KivoSeedance25FlashMaxSeconds())
}

// flash 那一路的窗口与豆包那一路**各自独立**：改一个不许影响另一个。
func TestKivoFlashWindowIsIndependent(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_min_seconds":10,"seedance25_kivo_max_seconds":20,`+
		`"seedance25_kivo_flash_min_seconds":5,"seedance25_kivo_flash_max_seconds":8}`)

	assert.True(t, KivoSeedance25FlashSecondsAllowed(5))
	assert.True(t, KivoSeedance25FlashSecondsAllowed(8))
	assert.False(t, KivoSeedance25FlashSecondsAllowed(4))
	assert.False(t, KivoSeedance25FlashSecondsAllowed(9))

	// 豆包那一路仍是 10–20
	assert.True(t, KivoSeedance25SecondsAllowed(10))
	assert.False(t, KivoSeedance25SecondsAllowed(5))
}

// Merge 版窗口：非法组合拒绝且原样返回；只传一侧时另一侧保持。
func TestMergeKivoFlashWindow(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_flash_min_seconds":5,"seedance25_kivo_flash_max_seconds":30}`)
	base := Get()

	rejected, ok := MergeKivoFlashWindow(base, intPtr(20), intPtr(10))
	assert.False(t, ok, "min > max 必须拒绝")
	assert.Equal(t, 5, rejected.Seedance25KivoFlashMinSeconds, "拒绝时不得改动原值")
	assert.Equal(t, 30, rejected.Seedance25KivoFlashMaxSeconds, "拒绝时不得改动原值")

	onlyMin, ok := MergeKivoFlashWindow(base, intPtr(8), nil)
	assert.True(t, ok)
	assert.Equal(t, 8, onlyMin.Seedance25KivoFlashMinSeconds)
	assert.Equal(t, 30, onlyMin.Seedance25KivoFlashMaxSeconds, "没传的一侧保持原值")
}
