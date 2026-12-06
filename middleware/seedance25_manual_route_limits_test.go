package middleware

// T3-flash / T5 改派的两道闸门（2026-12-06 用户需求）。
//
// 用户原话：「我想把 t3 和 seedance-2.5-kivo 都路由到豆包的模型，并且可以选择
// 条件」—— kivo 的条件门在 seedance25_manual_route_test.go 里已经验过，
// 本文件验 T3-flash/T5 这一组：
//
//  1. 窗口外一个字节都不改（留在 MegaAI 原链路，客户照常出片）；
//  2. 窗口内照常改派（闭区间：min 那一秒命中）；
//  3. 配额用满时即使窗口合适也不改派；
//  4. 改派成功只打标记、**不扣额度**（计数发生在任务落库之后）；
//  5. 两组配额互不连坐：kivo 满了不影响 T3/T5，反之亦然。

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/stretchr/testify/assert"
)

// T3 的时长窗口：窗口外的请求留在 MegaAI，且不许写计费原点。
func TestT3T5Seedance25KeepsSourceOutsideSecondsWindow(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":     true,
		"t3t5_seedance25_min_seconds": 20,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body) // 5 秒

	assert.Equal(t, seedanceroute_setting.MegaAIT3FlashModel, decodeBody(t, rec.body)["model"],
		"5 秒不在 ≥20 秒的窗口里，必须留在 MegaAI 原链路")
	assert.Empty(t, rec.originModel, "没改派就不该写计费原点")
	assert.False(t, rec.t3t5Rerouted, "没改派就不该打标记")
}

// 闭区间：20 秒请求命中 ≥20 的窗口。
func TestT3T5Seedance25RoutesInsideSecondsWindow(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":     true,
		"t3t5_seedance25_min_seconds": 20,
	})
	stubChannelAvailable(t, true)

	body := `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"20","ratio":"9:16"}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decodeBody(t, rec.body)["model"],
		"20 秒落在闭区间内，必须改派")
	assert.Equal(t, seedanceroute_setting.MegaAIT3FlashModel, rec.originModel)
}

// 配额用尽：即使窗口合适也不改派，请求留在原链路（不会 503，也不扣豆包额度）。
func TestT3T5Seedance25SkipsWhenDailyQuotaExhausted(t *testing.T) {
	dayKey := seedanceroute_setting.T3T5Seedance25QuotaDayKey(nowUnixForTest())
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":      true,
		"t3t5_seedance25_max_per_day":  1,
		"t3t5_seedance25_routed_count": 1,
		"t3t5_seedance25_count_day":    dayKey,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body)

	assert.Equal(t, seedanceroute_setting.MegaAIT3FlashModel, decodeBody(t, rec.body)["model"],
		"配额满了必须留在原链路")
	assert.Empty(t, rec.originModel)
	assert.False(t, rec.t3t5Rerouted)
}

// 改派成功只打标记，**不**在这里计数：计数发生在任务落库之后
// （controller/relay.go → service.ObserveT3T5Seedance25Accepted），
// 因为「送了」的定义是上游真接下了 —— 校验失败/被拒的单不该扣运营额度。
func TestT3T5Seedance25MarksRerouteForAcceptedCounting(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":     true,
		"t3t5_seedance25_max_per_day": 3,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body)

	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decodeBody(t, rec.body)["model"],
		"配额未满，正常改派")
	assert.True(t, rec.t3t5Rerouted, "改派成功后必须打标记，否则受理后不会计数")
	assert.False(t, rec.kivoRerouted, "T3/T5 不许打 kivo 的标记（两个配额各自独立）")
	assert.Equal(t, 0, seedanceroute_setting.T3T5Seedance25RoutedToday(nowUnixForTest()),
		"中间件不许自己扣额度：本机还没有任务落库")
}

// 不限条数时中间件也不许写库：一天几千条请求不该刷 options 表。
func TestT3T5Seedance25DoesNotTouchPolicyWhenQuotaUnlimited(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{"t3t5_seedance25_enabled": true})
	stubChannelAvailable(t, true)

	before := seedanceroute_setting.MarshalJSONString()
	runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body)

	assert.Equal(t, before, seedanceroute_setting.MarshalJSONString(),
		"不限条数时不许改动路由策略")
}

// kivo 的配额满了不许连坐 T3/T5（两颗按钮各管各的额度）。
func TestT3T5Seedance25NotAffectedByKivoQuota(t *testing.T) {
	dayKey := seedanceroute_setting.KivoSeedance25QuotaDayKey(nowUnixForTest()) //nolint:staticcheck // 特意取 kivo 的周期键写 kivo 的计数
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":      true,
		"t3t5_seedance25_max_per_day":  5,
		"seedance25_kivo_enabled":      true,
		"seedance25_kivo_max_per_day":  1,
		"seedance25_kivo_routed_count": 1,
		"seedance25_kivo_count_day":    dayKey,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body)

	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decodeBody(t, rec.body)["model"],
		"kivo 满额不许挡住 T3/T5 的改派")
	assert.True(t, rec.t3t5Rerouted)
}
