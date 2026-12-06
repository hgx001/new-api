package service

// T3-flash / T5 改派的每日条数计数（2026-12-06 用户需求）。
//
// 语义：「一天最多把多少条 T3-seedance-2.5-flash / T5-seedance-2.5 送去豆包」。
// 送满即停 —— 后续这类请求留在 MegaAI 原链路（不报错、不扣豆包额度）。
//
// 与 kivo 那一路（service/video_route_kivo_quota.go）**同构但独立**：
//
//	kivo　　：只计 seedance-2.5-kivo（有赞按秒商品），配额存在
//	          seedance25_kivo_* 字段组里；
//	T3/T5　 ：只计 flash / T5（MegaAI 按次商品），配额存在
//	          t3t5_seedance25_* 字段组里。
//
// 为什么不共用一个计数器：两条成本曲线完全不同（按秒 vs 按次），
// 共用会让一边的受理悄悄吃掉另一边的额度，运营永远对不上账。
//
// 计数口径（与 kivo、豆包链路接单计数一致）：打在**上游受理成功**之后。
// 打在请求进来时会把校验失败（例如空 prompt 被本地 400）、目标无渠道、
// 被上游内容审核拒绝的请求都算进去，额度白扣 —— 运营看到「15 条用完了」
// 而豆包实际只跑了 4 单，且找不到是哪 11 单在浪费额度。

import (
	"context"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

// ObserveT3T5Seedance25Accepted 在**上游受理成功一条 T3-flash/T5 改派**后调用。
//
// 返回 true 表示「这一条把当日配额用满了」（调用方可以据此打日志/告警）。
//
// 未配上限（0 = 不限）时是零开销的：不读策略、不加锁、不写库 ——
// 默认状态下每条请求都写一次 options 表是纯浪费。
func ObserveT3T5Seedance25Accepted() bool {
	if seedanceroute_setting.T3T5Seedance25MaxPerDay() <= 0 {
		return false
	}

	// 与豆包链路、kivo 共用同一把「路由策略写锁」：几路都会改 seedanceroute
	// 的同一份 option JSON，各用一把锁等于没有锁（同一个 key 的两次 Save
	// 会互相覆盖，丢掉别处的计数）。
	doubaoLimitMu.Lock()
	defer doubaoLimitMu.Unlock()

	now := time.Now().Unix()
	// 加锁后重新判一次：进临界区前那次读可能已经过期（别的请求刚送满）。
	if seedanceroute_setting.T3T5Seedance25QuotaExhausted(now) {
		return true
	}

	policy := seedanceroute_setting.WithT3T5Seedance25RoutedIncrement(now)
	if err := persistRoutePolicy(policy); err != nil {
		// 落库失败不能让客户的请求崩掉 —— 任务已经受理、额度已经花出去了。
		// 计数只是运营的额度台账，下一条受理还会再试一次。
		logger.LogWarn(context.Background(), fmt.Sprintf(
			"T3/T5 改派计数写入失败（下一条会再试）：%d/%d err=%v",
			policy.T3T5Seedance25RoutedCount, policy.T3T5Seedance25MaxPerDay, err))
		return false
	}

	logger.LogInfo(context.Background(), fmt.Sprintf(
		"T3/T5 改派计数：今日已送 %d/%d 条", policy.T3T5Seedance25RoutedCount,
		policy.T3T5Seedance25MaxPerDay))

	return policy.T3T5Seedance25RoutedCount >= policy.T3T5Seedance25MaxPerDay
}
