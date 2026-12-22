package middleware

// 「seedance-2.0fast 优先豆包 / 关掉直走 m1」的最终出口开关（2026-12-22 用户口径）。
//
// 商品背景：seedance-2.0fast 是一个对客商品、两条执行链路，两条链路**规格与价格
// 完全一致**（4–15 秒、480p/720p、480p ¥0.11 / 720p ¥0.18 元每秒）：
//
//	首选：豆包官网 Fast（manwu ch20）
//	兜底：seedance-2.0-fast-m1（MegaAI ch33）
//
// 本中间件只在开关**关闭**时生效：把执行模型直接改成 m1，豆包一个请求都不发。
// 开关打开（默认）时什么都不做 —— 主链路就是豆包，失败兜底由
// controller/relay_task_fallback.go 在提交失败后做一次（那里要看到真实失败码）。
//
// ## 为什么必须排在所有规则之后、Distribute 之前
//
// 1. 前面的规则会**改派进** seedance-2.0fast（促销族短时长 → 豆包 Fast）。
//    排最后才看得到"最终执行的是不是这个商品"，关掉豆包时这些单也一起改走 m1；
//    排前面的话它们会被后面的规则再改回豆包，开关形同虚设。
// 2. Distribute 按 body 里的 model 选渠道，必须早于它。
//
// ## 计费与展示
//
// 改写只带 RouteOriginModel（沿用 applyRewrittenBodyKeepingOrigin：前面规则已经
// 写过原点就不覆盖）—— 客户买 seedance-2.0fast 就按它的价收、账单与任务里的
// 模型名也不变。m1 与它**同价同档**，所以换货不影响金额。

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"

	"github.com/gin-gonic/gin"
)

// Seedance20FastDoubaoRoute 是「豆包优先」开关的出口执行者。
func Seedance20FastDoubaoRoute() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
			c.Next()
			return
		}
		// /remix 的模型由原任务决定，改名会破坏 remix 语义。
		if strings.HasSuffix(c.Request.URL.Path, "/remix") {
			c.Next()
			return
		}
		body, ok := readJSONRequestBody(c)
		if !ok {
			c.Next()
			return
		}
		modelName, _ := body["model"].(string)
		if strings.TrimSpace(modelName) != seedanceroute_setting.Seedance20FastDoubaoModel {
			c.Next()
			return
		}
		// 默认优先豆包：开关打开时主链路原样发出，兜底交给提交失败回路。
		if seedanceroute_setting.IsSeedance20FastDoubaoPreferred() {
			c.Next()
			return
		}
		body["model"] = seedanceroute_setting.Seedance20FastM1FallbackModel
		if !applyRewrittenBodyKeepingOrigin(c, body, seedanceroute_setting.Seedance20FastDoubaoModel) {
			c.Next()
			return
		}
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由：豆包优先开关已关闭，%s 直走 %s（计费仍按 %s）",
			seedanceroute_setting.Seedance20FastDoubaoModel,
			seedanceroute_setting.Seedance20FastM1FallbackModel,
			seedanceroute_setting.Seedance20FastDoubaoModel))
		c.Next()
	}
}
