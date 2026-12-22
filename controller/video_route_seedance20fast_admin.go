package controller

// seedance-2.0fast 的「豆包优先 / 关掉直走 m1」后台开关（2026-12-22 用户口径）。
//
// 商品：seedance-2.0fast = 一个对客商品、两条执行链路（豆包官网 Fast / MegaAI m1），
// 两条链路规格与价格完全一致（4–15 秒、480p ¥0.11 / 720p ¥0.18 元每秒）。
//
//	打开（默认）：豆包优先；提交失败（确定未受理的 4xx）兜底一次 m1。
//	关闭：middleware/seedance20fast_doubao_route.go 直接把执行模型改成 m1，
//	      豆包一个请求都不发（成本/稳定性应急开关）。
//
// 与「豆包链路开关」（/policy/doubao-link）的区别：那个开关管的是**促销族**
// （seedance2.5）的成本调度，会把特惠/活动留在常驻链路；本开关只换
// seedance-2.0fast 这一个商品的供货方，不碰任何别的规则。

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// seedance20FastDoubaoSwitchRequest 用指针收 enabled：
// 不传（nil）必须报错 —— 少写一个字段会把豆包线路静默切走。
type seedance20FastDoubaoSwitchRequest struct {
	Enabled *bool `json:"enabled"`
}

// SetSeedance20FastDoubaoAdmin 切换「seedance-2.0fast 是否优先走豆包官网」。
func SetSeedance20FastDoubaoAdmin(c *gin.Context) {
	setSeedance20FastDoubaoAdmin(c, saveRoutePolicy, recordManageAudit)
}

// setSeedance20FastDoubaoAdmin 是唯一实现（依赖注入理由同 setDoubaoFastShortAdmin）。
func setSeedance20FastDoubaoAdmin(
	c *gin.Context,
	save func(seedanceroute_setting.Policy) error,
	audit func(*gin.Context, string, map[string]interface{}),
) {
	var req seedance20FastDoubaoSwitchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid request body",
		})
		return
	}
	if req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "enabled is required",
		})
		return
	}

	policy := seedanceroute_setting.WithSeedance20FastDoubaoEnabled(*req.Enabled)
	if err := save(policy); err != nil {
		common.SysLog("update seedance-2.0fast doubao switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	audit(c, "video_route.seedance_20_fast_doubao_switch", map[string]interface{}{
		"enabled": *req.Enabled,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}
