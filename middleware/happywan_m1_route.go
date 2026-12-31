package middleware

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel/task/youzanwan3"
	"github.com/QuantumNous/new-api/setting/happywanm1route_setting"
)

// happywanM1PrimaryTargets 是 2026-12-28 用户口径的「最高优先级主力路由」：
//
//	happywan        → happywan-m1（MegaAI ch33）
//	happywan-prime  → happywan-prime-m1（MegaAI ch33）
//
// 与 HappyWanOrbiRoute（happywan-orbi / z-happywan-prime 成本分流）的关系：
// 本中间件排在 HappyWanOrbiRoute **之前**，改派成功后写入 RouteOriginModel，
// 后面的分流中间件会因「已被前置路由改派过」自动跳过，因此这里是最高优先级。
//
// 计费口径 = 源模型 happywan / happywan-prime（对客价 ¥0.18/0.31/0.57 与
// ¥0.258/0.466/0.869），高于 MegaAI m1 上游成本（0.12/0.15/0.47 与
// 0.18/0.26/0.69），不倒挂；模型公开名、账单与日志展示都不变。
//
// 准入（任一不满足就放行原链路，绝不挡客户）：
//   - POST 且非 /remix；无前置 RouteOriginModel；
//   - 目标模型在当前分组有可用渠道；
//   - 生成秒数落在 MegaAI m1 的 4–45 秒（源模型允许 2 秒起，2–3 秒留原链路）；
//   - 分辨率落在 480P / 720P / 1080P，并把源模型口径的 seconds / resolution /
//     ratio 显式钉死（m1 缺省 480P、源缺省 720P，不钉死会静默降档）。
var happywanM1PrimaryTargets = map[string]string{
	"happywan":       "happywan-m1",
	"happywan-prime": "happywan-prime-m1",
}

func HappyWanM1Route() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		if strings.HasSuffix(c.Request.URL.Path, "/remix") {
			c.Next()
			return
		}
		if common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel) != "" {
			c.Next()
			return
		}
		body, ok := readJSONRequestBody(c)
		if !ok {
			c.Next()
			return
		}
		modelName, _ := body["model"].(string)
		modelName = strings.TrimSpace(modelName)
		target, ok := happywanM1PrimaryTargets[modelName]
		if !ok {
			c.Next()
			return
		}
		if !happywanm1route_setting.IsEnabled() {
			c.Next()
			return
		}
		// 熔断：m1 近期连续拒单且常驻模型重提成功 → 本轮留在源模型，不再先撞一次。
		if open, until, reason := happywanm1route_setting.BreakerOpen(target, time.Now().Unix()); open {
			logger.LogInfo(c, fmt.Sprintf(
				"主力路由跳过 %s → %s：%s 熔断中（至 %s，原因：%s）",
				modelName, target, target, time.Unix(until, 0).Format("2006-01-02 15:04:05"), reason))
			c.Next()
			return
		}
		if !channelAvailabilityProbe(c, target) {
			logger.LogInfo(c, fmt.Sprintf("主力路由跳过 %s → %s：目标在当前分组下没有可用渠道", modelName, target))
			c.Next()
			return
		}
		req, err := happyWanTaskRequestFromBody(body)
		if err != nil {
			c.Next()
			return
		}
		seconds, resolution, ratio, ok := youzanwan3.HappyWanEffectiveParams(req)
		if !ok || seconds < 4 || seconds > 45 {
			c.Next()
			return
		}
		switch strings.ToUpper(resolution) {
		case "480P", "720P", "1080P":
		default:
			c.Next()
			return
		}
		newBody, ok := rewriteHappyWanBodyForTarget(body, req, target)
		if !ok {
			c.Next()
			return
		}
		if !applyRewrittenBody(c, newBody, modelName) {
			c.Next()
			return
		}
		// 目标 adaptor 的分辨率档差与源模型不同（m1 720P 0.20/0.17 vs 源 0.31/0.18），
		// 必须写源模型口径的 size 倍率让 applyRouteBillingSizeRatio 覆盖，否则少收。
		if ratio, ok := youzanwan3.HappyWanBillingSizeRatio(modelName, resolution); ok {
			common.SetContextKey(c, constant.ContextKeyRouteBillingSizeRatio, ratio)
		}
		logger.LogInfo(c, fmt.Sprintf("主力路由：%s → %s（%d 秒 / %s / %s），对客模型与计费口径不变",
			modelName, target, seconds, resolution, ratio))
		c.Next()
	}
}
