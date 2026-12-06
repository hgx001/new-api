package middleware

// 改派「在途占位」在中间件里的行为（2026-12-06 审查补丁）。
//
// 置位层的原子性由 setting 包的 manual_route_slots_test.go 锁住；这里验三件
// 只有走到中间件才看得见的事：
//
//  1. 在途占位把闸门算进去：上限 1、已占 1 时请求必须留在原链路；
//  2. 占位在请求结束后**一定**还回去（漏还 = 额度被永久吃掉，15 条/天
//     会变成「用了几条就再也送不出去」）；
//  3. 只有真正改派成功的那条才占着槽位到请求结束 —— 被挡板拦下的请求
//     不该压着额度。

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// drainManualRouteSlots 清空两组在途计数（用例之间不许互相污染）。
func drainManualRouteSlots() {
	for seedanceroute_setting.KivoSeedance25Inflight() > 0 {
		seedanceroute_setting.ReleaseKivoSeedance25Slot()
	}
	for seedanceroute_setting.T3T5Seedance25Inflight() > 0 {
		seedanceroute_setting.ReleaseT3T5Seedance25Slot()
	}
}

// 在途占位占满额度时，新请求必须留在 MegaAI 原链路。
func TestT3T5Seedance25InflightSlotBlocksNewRequest(t *testing.T) {
	drainManualRouteSlots()
	t.Cleanup(drainManualRouteSlots)
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":     true,
		"t3t5_seedance25_max_per_day": 1,
	})
	stubChannelAvailable(t, true)

	// 模拟「已有一条正在改派途中」：额度 1 已被占。
	require.True(t, seedanceroute_setting.ReserveT3T5Seedance25Slot(nowUnixForTest()))

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body)

	assert.Equal(t, seedanceroute_setting.MegaAIT3FlashModel, decodeBody(t, rec.body)["model"],
		"额度已被在途请求占用，这条必须留在原链路")
	assert.False(t, rec.t3t5Rerouted)
	assert.Equal(t, 1, seedanceroute_setting.T3T5Seedance25Inflight(),
		"被拦下的请求不许给自己占位（否则额度会被白吃）")
}

// 改派成功后槽位必须还回去：漏还的话额度用一条少一条。
func TestT3T5Seedance25ReleasesSlotAfterRequest(t *testing.T) {
	drainManualRouteSlots()
	t.Cleanup(drainManualRouteSlots)
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":     true,
		"t3t5_seedance25_max_per_day": 5,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body)

	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decodeBody(t, rec.body)["model"])
	assert.True(t, rec.t3t5Rerouted)
	assert.Equal(t, 0, seedanceroute_setting.T3T5Seedance25Inflight(),
		"请求结束后槽位必须还回去，否则额度会一条条漏光")
}

// 被挡板拦下的请求（这里用「带参考视频」）不该占槽位 ——
// 它注定不改派，压着额度只会把能送的单挡在门外。
func TestT3T5Seedance25BlockedRequestHoldsNoSlot(t *testing.T) {
	drainManualRouteSlots()
	t.Cleanup(drainManualRouteSlots)
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":     true,
		"t3t5_seedance25_max_per_day": 1,
	})
	stubChannelAvailable(t, true)

	body := `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"5",` +
		`"metadata":{"media":[{"type":"reference_video","url":"https://example.com/a.mp4"}]}}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, seedanceroute_setting.MegaAIT3FlashModel, decodeBody(t, rec.body)["model"])
	assert.Equal(t, 0, seedanceroute_setting.T3T5Seedance25Inflight(),
		"带参考视频的请求不改派，绝不能占着额度")
}

// kivo 的在途占位不许连坐 T3/T5（两组额度各自独立）。
func TestKivoInflightSlotDoesNotBlockT3T5(t *testing.T) {
	drainManualRouteSlots()
	t.Cleanup(drainManualRouteSlots)
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":     true,
		"t3t5_seedance25_max_per_day": 1,
		"seedance25_kivo_enabled":     true,
		"seedance25_kivo_max_per_day": 1,
	})
	stubChannelAvailable(t, true)

	require.True(t, seedanceroute_setting.ReserveKivoSeedance25Slot(nowUnixForTest()))

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body)

	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decodeBody(t, rec.body)["model"],
		"kivo 满额不许影响 T3/T5")
	assert.Equal(t, 0, seedanceroute_setting.T3T5Seedance25Inflight())
}
