package service

// kivo 改派的每日条数计数（2026-12-04 用户需求）。
//
// 语义：「一天最多把多少条 seedance-2.5-kivo 送去豆包」。送满即停 ——
// 后续 kivo 请求留在有赞原链路（不报错、不扣豆包额度）。
//
// 计数打在**上游受理成功**之后，与豆包链路接单计数（video_route_doubao_limit.go）
// 同一口径，理由也一样：
//
//	打在请求进来时 —— 校验失败（例如空 prompt 被本地 400）、目标无渠道、
//	  被上游内容审核拒绝的请求都会被算进去，额度白扣。运营看到「10 条用完了」
//	  而豆包实际只跑了 4 单，且找不到是哪 6 单在浪费额度。
//	打在受理成功之后 —— 计的每一条都是上游真接下了的、真的会消耗额度的单。
//
// 与豆包链路接单计数的区别（刻意不同，不要合并）：
//
//	豆包链路：计的是**所有**落到 seedance-2-5 的改派单（促销族 + 班车），
//	          额度是上游按成功单结算的，运营按「这批只接 3 单」发放。
//	kivo　　：只计 kivo 这一个源商品，与促销族互不偷额度；
//	          周期是**每日**（北京时间 02:00 滚动），不是「手动发一批」。
//
// 周期滚动由 setting 层的时间键决定：计数存在 policy 里带一个日期键
// （Seedance25KivoCountDay），跨周期读作 0，因此这里不需要任何定时任务。

import (
	"context"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

// ObserveKivoSeedance25Accepted 在**上游受理成功一条 kivo 改派**后调用。
//
// 返回 true 表示「这一条把当日配额用满了」（调用方可以据此打日志/告警）。
//
// 未配上限（0 = 不限）时是零开销的：不读策略、不加锁、不写库 ——
// 默认状态下每条 kivo 请求都写一次 options 表是纯浪费。
func ObserveKivoSeedance25Accepted() bool {
	if seedanceroute_setting.KivoSeedance25MaxPerDay() <= 0 {
		return false
	}

	// 与豆包链路共用同一把「路由策略写锁」：两边都会改 seedanceroute 的
	// option JSON，各用一把锁等于没有锁（同一个 key 的两次 Save 会互相覆盖，
	// 丢掉对方的计数）。
	doubaoLimitMu.Lock()
	defer doubaoLimitMu.Unlock()

	now := time.Now().Unix()
	// 加锁后重新判一次：进临界区前那次读可能已经过期（别的请求刚送满）。
	if seedanceroute_setting.KivoSeedance25QuotaExhausted(now) {
		return true
	}

	policy := seedanceroute_setting.WithKivoSeedance25RoutedIncrement(now)
	if err := persistRoutePolicy(policy); err != nil {
		// 落库失败不能让客户的请求崩掉 —— 任务已经受理、额度已经花出去了。
		// 计数只是运营的额度台账，下一条受理还会再试一次。
		logger.LogWarn(context.Background(), fmt.Sprintf(
			"kivo 改派计数写入失败（下一条会再试）：%d/%d err=%v",
			policy.Seedance25KivoRoutedCount, policy.Seedance25KivoMaxPerDay, err))
		return false
	}

	logger.LogInfo(context.Background(), fmt.Sprintf(
		"kivo 改派计数：今日已送 %d/%d 条", policy.Seedance25KivoRoutedCount,
		policy.Seedance25KivoMaxPerDay))

	return policy.Seedance25KivoRoutedCount >= policy.Seedance25KivoMaxPerDay
}
