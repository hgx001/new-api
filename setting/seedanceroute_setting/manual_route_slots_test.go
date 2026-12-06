package seedanceroute_setting

// 改派「在途占位」（2026-12-06 审查发现后补，用户当日拍板「实现严格封顶」）。
//
// 审查发现的洞：每日条数的判定在 middleware（读计数）、+1 在受理之后
// （service.Observe*），两处之间没有互斥 —— 同一瞬间的 N 条请求会一起读到
// 「还没满」而全部送出去，闸门在批量提交下失效。
//
// 本文件锁住补丁的契约：
//
//  1. 上限内能占、占满就拒（含在途：routed + inflight >= max）；
//  2. 释放后可再占（幂等，不会把计数减成负数）；
//  3. 未配上限时不拦（但占位与释放仍成对，避免把别人的槽位减掉）；
//  4. kivo 与 T3/T5 两组占位互相独立（不许一边压住另一边）。

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// resetManualRouteSlots 把两组在途计数清零，避免用例之间互相污染。
func resetManualRouteSlots() {
	for KivoSeedance25Inflight() > 0 {
		ReleaseKivoSeedance25Slot()
	}
	for T3T5Seedance25Inflight() > 0 {
		ReleaseT3T5Seedance25Slot()
	}
}

func slotTestNow() int64 {
	return time.Date(2026, 12, 6, 15, 0, 0, 0, beijingZone).Unix()
}

// 上限 2：前两条能占，第三条必须被拒（这正是并发批量提交时被放行的那条）。
func TestT3T5ReserveSlotStopsAtMax(t *testing.T) {
	resetManualRouteSlots()
	t.Cleanup(resetManualRouteSlots)
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":2}`)
	now := slotTestNow()

	assert.True(t, ReserveT3T5Seedance25Slot(now), "第 1 条该占上")
	assert.True(t, ReserveT3T5Seedance25Slot(now), "第 2 条该占上")
	assert.False(t, ReserveT3T5Seedance25Slot(now), "第 3 条必须被拒 —— 否则就是超发")
	assert.Equal(t, 2, T3T5Seedance25Inflight())
}

// 已送 + 在途共同占额度：routed=1、上限 2 时只能再占 1 个。
func TestT3T5ReserveSlotCountsRoutedPlusInflight(t *testing.T) {
	resetManualRouteSlots()
	t.Cleanup(resetManualRouteSlots)
	now := slotTestNow()
	dayKey := T3T5Seedance25QuotaDayKey(now)
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":2,`+
		`"t3t5_seedance25_routed_count":1,"t3t5_seedance25_count_day":"`+dayKey+`"}`)

	assert.True(t, ReserveT3T5Seedance25Slot(now), "已送 1 + 在途 0 < 2，该占上")
	assert.False(t, ReserveT3T5Seedance25Slot(now), "已送 1 + 在途 1 = 2，必须拒")
}

// 释放后可再占；多释放一次不会把在途计数减成负数。
func TestT3T5ReserveSlotReleasedIsReusable(t *testing.T) {
	resetManualRouteSlots()
	t.Cleanup(resetManualRouteSlots)
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":1}`)
	now := slotTestNow()

	assert.True(t, ReserveT3T5Seedance25Slot(now))
	assert.False(t, ReserveT3T5Seedance25Slot(now))
	ReleaseT3T5Seedance25Slot()
	ReleaseT3T5Seedance25Slot() // 多释放一次：必须幂等
	assert.Equal(t, 0, T3T5Seedance25Inflight())
	assert.True(t, ReserveT3T5Seedance25Slot(now), "释放后必须能再占")
}

// 未配上限（0 = 不限）：永远能占，但占位/释放仍成对（不许把别人的槽位减掉）。
func TestT3T5ReserveSlotUnlimitedNeverBlocks(t *testing.T) {
	resetManualRouteSlots()
	t.Cleanup(resetManualRouteSlots)
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true}`)
	now := slotTestNow()

	for i := 0; i < 50; i++ {
		assert.True(t, ReserveT3T5Seedance25Slot(now), "不限时不许拦任何一条")
	}
	assert.Equal(t, 50, T3T5Seedance25Inflight(), "不限也要记账，否则释放会减错别人的槽位")
	for KivoSeedance25Inflight() > 0 {
		ReleaseKivoSeedance25Slot()
	}
	for i := 0; i < 50; i++ {
		ReleaseT3T5Seedance25Slot()
	}
	assert.Equal(t, 0, T3T5Seedance25Inflight())
}

// 两组额度互相独立：kivo 占满不影响 T3/T5 占位，反之亦然。
func TestReserveSlotGroupsAreIndependent(t *testing.T) {
	resetManualRouteSlots()
	t.Cleanup(resetManualRouteSlots)
	now := slotTestNow()
	withT3T5Policy(t, `{"t3t5_seedance25_enabled":true,"t3t5_seedance25_max_per_day":1,`+
		`"seedance25_kivo_enabled":true,"seedance25_kivo_max_per_day":1}`)

	assert.True(t, ReserveKivoSeedance25Slot(now))
	assert.False(t, ReserveKivoSeedance25Slot(now), "kivo 自己那条满了")
	assert.True(t, ReserveT3T5Seedance25Slot(now), "kivo 满额不许连坐 T3/T5")
	assert.False(t, ReserveT3T5Seedance25Slot(now), "T3/T5 自己那条也满了")
	assert.Equal(t, 1, KivoSeedance25Inflight())
	assert.Equal(t, 1, T3T5Seedance25Inflight())
}
