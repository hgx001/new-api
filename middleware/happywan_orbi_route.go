package middleware

// happywan / happywan-prime 的成本分流（2026-12-18）。
//
//	客户请求  happywan        →  上游实际执行 happywan-orbi
//	客户请求  happywan-prime  →  上游实际执行 z-happywan-prime
//
// 为什么要分流：两对是**独立商品**（不是别名），但上游秒价差得不小 ——
// orbi 0.116/0.185/0.277、z-prime 0.156/0.234/0.351（元/秒，480/720/1080P），
// 而常驻的 happywan / -prime 是 0.13/0.26/0.52 与 0.208/0.416/0.819。
// 客户看到的仍是旧模型与旧价格（计费原点 = RouteOriginModel），
// 变的只有我们付给上游的钱。
//
// ───────────────────────── 为什么是「改写 body」而不是换渠道 ─────────────────────────
//
// 两个目标与源**同渠道**（有赞 Wan3，ch17），换渠道没有收益；而「按 body 的
// model 选渠道」是框架的既定机制 —— 改写 body 的 model 后，Distribute 会用目标
// 模型解析路由，目标被下架/缺渠道时会在准入阶段直接被挡掉（见下面的可用性预检）。
//
// ───────────────────────── 准入：任一条不满足就留在原模型 ─────────────────────────
//
// 判据一条都不在中间件里新写：全部调用 youzanwan3 的导出封装
// （ValidateHappyWanRouteTarget = buildMedia + validateMedia + 各模型的时长/
// 分辨率/画幅边界）。两套判据迟早漂，而漂的后果是「分流过去的请求被上游 400」。
//
// 具体会挡住的形态（都是「分流过去一定跑不通」或「语义会变」）：
//
//	· 时长越界：happywan 允许 2 秒起，orbi 下界 10 秒；prime 允许 2 秒起，
//	  z-prime 下界 5 秒 —— 越界留在常驻模型（按秒计费，夹紧＝改客户实付秒数）。
//	· 画幅不在目标白名单：z-prime 只支持 16:9 / 9:16，而源模型缺省是
//	  **adaptive** —— 客户不指定画幅时也不分流（用户 2026-12-18 口径：
//	  不替客户钉死画幅）。
//	· 带参考音频且目标是 orbi：orbi 上游约束「每段音频 ≤10 秒」，而单段时长
//	  只能靠提交前的网络探测得到，路由层预检做不到 —— 不分流（同口径）。
//	· 参考视频 >1 段（orbi 只收 1 段）、素材合计超目标上限（61 / 70）。
//	· 目标模型在当前分组没有可用渠道。
//
// ───────────────────────── 参数固化：把「缺省差异」显式钉死 ─────────────────────────
//
// 源与目标的缺省值不一样，不钉死就是静默改档：
//
//	时长：源缺省 15 秒  vs  orbi 10 秒 / z-prime 5 秒
//	分辨率：源缺省 720P vs  orbi 480P
//	画幅：源缺省 adaptive vs 目标 16:9
//
// 所以改写时把「源模型口径」的 seconds / resolution / ratio **显式写进 body**，
// 让目标上游收到的参数与源链路本来会收到的逐字一致（客户显式传的值本来就会被
// 原样保留 —— HappyWanEffectiveParams 走的就是源模型的解析口径）。
//
// ───────────────────────── 失败兜底与熔断 ─────────────────────────
//
// 准入只能挡住「预检就能看出跑不通」的请求；剩下的是上游临时不可用
// （模型被禁用 / 线路缺失）。这类失败由 adaptor 的 applyResidentFallback 兜底：
// **确定性未受理**的上游回包 → 用常驻模型重提一次；重提成功即证明是便宜模型
// 的问题，计入熔断（happywanroute_setting），连续命中后这里直接不分流，
// 不必每个请求先撞一次失败。
//
// ⚠️ 顺序：必须早于 Distribute（渠道是读 body 的 model 选定的），
// 也必须晚于 CaptureTaskRequestParams（日志要展示客户原始参数）。
// 与促销族 / 万相族各条规则的源模型无交集（它们只认 seedance2.5-* / wan3*）。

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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/happywanroute_setting"
)

// HappyWanOrbiRoute 把 happywan / happywan-prime 的可兼容请求分流到更便宜的
// 新模型（happywan-orbi / z-happywan-prime）。
func HappyWanOrbiRoute() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		// remix 基于原任务再生成，参数由原任务决定，改名会破坏其语义。
		if strings.HasSuffix(c.Request.URL.Path, "/remix") {
			c.Next()
			return
		}
		// 已被前置规则改派过：本源模型不该再被二次改写。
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
		target, ok := happywanroute_setting.TargetFor(modelName)
		if !ok {
			c.Next()
			return
		}

		// 熔断：目标模型近期被证明不可用 → 本单直接走常驻模型，不再先撞一次。
		if open, until, reason := happywanroute_setting.BreakerOpen(target, time.Now().Unix()); open {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 happywan 分流：%s 熔断中（至 %s，原因：%s）",
				target, time.Unix(until, 0).Format("2006-01-02 15:04:05"), reason))
			c.Next()
			return
		}

		req, err := happyWanTaskRequestFromBody(body)
		if err != nil {
			// 解析不了就让源 adaptor 按它自己的规则处理（通常是 400 参数错误），
			// 不在路由层替它判。
			c.Next()
			return
		}

		// 准入：目标模型的素材契约 + 时长/分辨率/画幅边界（纯解析，不碰网络）。
		if err := youzanwan3.ValidateHappyWanRouteTarget(req, target); err != nil {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 happywan 分流（%s → %s）：%v", modelName, target, err))
			c.Next()
			return
		}
		// 目标模型没有可用渠道 → 不分流（改写后重试只会用目标模型名重选渠道）。
		if !channelAvailabilityProbe(c, target) {
			logger.LogInfo(c, fmt.Sprintf(
				"条件路由跳过 happywan 分流：%s 在当前分组下没有可用渠道", target))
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

		seconds, resolution, ratio, _ := youzanwan3.HappyWanEffectiveParams(req)
		logger.LogInfo(c, fmt.Sprintf(
			"条件路由：%s 分流到 %s（%d 秒 / %s / %s），对客模型与计费口径不变",
			modelName, target, seconds, resolution, ratio))
		c.Next()
	}
}

// happyWanTaskRequestFromBody 把请求体解析成与 adaptor 同一个结构体。
//
// 复用 TaskSubmitReq 的自定义反序列化（seconds 数字/字符串兼容、metadata
// 字符串/对象兼容），这样中间件的判据与提交阶段读到的参数**同源**。
func happyWanTaskRequestFromBody(body map[string]interface{}) (relaycommon.TaskSubmitReq, error) {
	var req relaycommon.TaskSubmitReq
	raw, err := common.Marshal(body)
	if err != nil {
		return req, err
	}
	if err := common.Unmarshal(raw, &req); err != nil {
		return req, err
	}
	return req, nil
}

// rewriteHappyWanBodyForTarget 组装分流后的请求体。
//
// 只改四个字段：
//
//	model      → 目标模型名
//	seconds    → 源模型口径的生成秒数（把 15 秒的缺省钉死，别让 orbi 变 10 秒）
//	resolution → 源模型口径的分辨率（把 720P 的缺省钉死，别让 orbi 降成 480P）
//	ratio      → 源模型口径的画幅（把 adaptive 钉死，别让目标按 16:9 出片）
//
// media / metadata / prompt / 其它字段原样保留：两个模型的报文体构造是同一个
// buildHappyWanRequestBody，字段形态完全一致，不需要搬运素材。
func rewriteHappyWanBodyForTarget(
	body map[string]interface{},
	req relaycommon.TaskSubmitReq,
	target string,
) (map[string]interface{}, bool) {
	seconds, resolution, ratio, ok := youzanwan3.HappyWanEffectiveParams(req)
	if !ok || seconds <= 0 || resolution == "" || ratio == "" {
		return nil, false
	}
	out := make(map[string]interface{}, len(body)+3)
	for key, value := range body {
		out[key] = value
	}
	out["model"] = target
	out["seconds"] = seconds
	out["resolution"] = resolution
	out["ratio"] = ratio
	return out, true
}
