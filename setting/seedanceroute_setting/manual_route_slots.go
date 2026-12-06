// Package seedanceroute_setting 的「改派在途占位」（2026-12-06 审查发现后补，
// 用户同日拍板「实现严格封顶」）。
//
// 问题：每日条数的**判定**在 middleware（读计数 → 决定改派），**+1** 在受理成功
// 之后（service.ObserveKivoSeedance25Accepted / ObserveT3T5Seedance25Accepted）。
// 两处之间没有原子占位 —— 同一瞬间进来的 N 条请求会全部读到「还没满」而一起
// 送出去，超发上界 = 那一刻的并发数。15 条/天的闸门在批量提交下形同虚设。
//
// 修法：改派前先**占一个槽**，请求结束（受理 / 拒单 / 本地失败，一律）再释放。
// 判定口径从「routed >= max」变成「routed + inflight >= max」。
//
// 刻意**不改**计数口径：额度仍然只在上游真受理后 +1（校验失败、目标无渠道、
// 被上游拒的单都不扣运营额度）。占位是**临时**的、不落库 —— 进程重启最多
// 丢一次在途占位（换来的是不必为每次改派写两次 options 表）。
//
// 两组各自独立：kivo 是有赞的按秒商品，T3-flash/T5 是 MegaAI 的按次商品，
// 额度互不侵犯，占位也必须分开（共用一个计数器会让两边互相偷额度）。
package seedanceroute_setting

import "sync"

var (
	// kivoSlotMu / kivoSlots 是 kivo 这一路的在途占位数。
	//
	// 加锁顺序约定：**先槽位锁、后策略读锁**（Reserve 内部就是这么做的）。
	// 反向（持有 mu 再取槽位锁）会与 Reserve 形成死锁 —— 目前没有任何路径
	// 这样用，改动本文件时别破坏这个顺序。
	kivoSlotMu sync.Mutex
	kivoSlots  int

	// t3t5SlotMu / t3t5Slots 是 T3-flash / T5 这一路的在途占位数。
	t3t5SlotMu sync.Mutex
	t3t5Slots  int
)

// ── kivo → seedance-2-5 ─────────────────────────────────────────────────

// ReserveKivoSeedance25Slot 尝试为一个即将改派的 kivo 请求占一个槽位。
//
// 返回 true = 占位成功，调用方**必须**在请求结束前调 ReleaseKivoSeedance25Slot；
// 返回 false = 本周期已满（含在途），请求应留在有赞原链路。
//
// 未配上限（0 = 不限）时照样占位：占位与释放必须成对，否则「改成不限」之后
// 释放会把别人刚占的槽位减掉（负数），闸门就永远拦不住。
func ReserveKivoSeedance25Slot(now int64) bool {
	kivoSlotMu.Lock()
	defer kivoSlotMu.Unlock()

	// 在锁内读策略：进锁前读到的 max/routed 可能已被别的请求刷新。
	maxPerDay := KivoSeedance25MaxPerDay()
	routed := KivoSeedance25RoutedToday(now)
	if maxPerDay > 0 && routed+kivoSlots >= maxPerDay {
		return false
	}
	kivoSlots++
	return true
}

// ReleaseKivoSeedance25Slot 释放一个 kivo 占位（幂等：没有占位时不减成负数）。
func ReleaseKivoSeedance25Slot() {
	kivoSlotMu.Lock()
	if kivoSlots > 0 {
		kivoSlots--
	}
	kivoSlotMu.Unlock()
}

// KivoSeedance25Inflight 返回当前在途占位数（日志/状态用）。
func KivoSeedance25Inflight() int {
	kivoSlotMu.Lock()
	defer kivoSlotMu.Unlock()
	return kivoSlots
}

// ── T3-flash / T5 → seedance-2-5 ────────────────────────────────────────

// ReserveT3T5Seedance25Slot 尝试为一个即将改派的 T3-flash/T5 请求占一个槽位。
// 语义与 ReserveKivoSeedance25Slot 完全一致（两组额度各自独立）。
func ReserveT3T5Seedance25Slot(now int64) bool {
	t3t5SlotMu.Lock()
	defer t3t5SlotMu.Unlock()

	maxPerDay := T3T5Seedance25MaxPerDay()
	routed := T3T5Seedance25RoutedToday(now)
	if maxPerDay > 0 && routed+t3t5Slots >= maxPerDay {
		return false
	}
	t3t5Slots++
	return true
}

// ReleaseT3T5Seedance25Slot 释放一个 T3/T5 占位（幂等）。
func ReleaseT3T5Seedance25Slot() {
	t3t5SlotMu.Lock()
	if t3t5Slots > 0 {
		t3t5Slots--
	}
	t3t5SlotMu.Unlock()
}

// T3T5Seedance25Inflight 返回当前在途占位数（日志/状态用）。
func T3T5Seedance25Inflight() int {
	t3t5SlotMu.Lock()
	defer t3t5SlotMu.Unlock()
	return t3t5Slots
}
