package controller

// 「MegaAI T3/T5 → seedance-2-5」手动改派开关的管理端接口（2026-12-04）。
//
// 与 video_route_wan3_guanwang_xindalu_admin.go 同构：一个开关 = T3/T5 这两个
// 对外模型由 MegaAI（ch33）还是漫屋（ch20）来跑。
//
// 与万相那两个换货开关不同：**不互斥**。T3/T5 是另一个商品，
// 打开它不影响任何其它开关（With 构造函数也只改本字段）。

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// t3t5Seedance25SwitchRequest 是「T3/T5 → seedance-2-5」开关的请求体。
type t3t5Seedance25SwitchRequest struct {
	// Enabled true = T3/T5 的请求改派 seedance-2-5；false = 留在 MegaAI 渠道。
	//
	// 用指针收：不传（nil）必须报错，不能默认成 false —— 少写一个字段
	// 会把一条正在跑的真实流量改派静默关掉。
	Enabled *bool `json:"enabled"`
}

// SetT3T5Seedance25Admin 切换「T3/T5 → seedance-2-5」改派开关。
func SetT3T5Seedance25Admin(c *gin.Context) {
	setT3T5Seedance25Admin(c, saveRoutePolicy, recordManageAudit)
}

func setT3T5Seedance25Admin(
	c *gin.Context,
	save func(seedanceroute_setting.Policy) error,
	audit func(*gin.Context, string, map[string]interface{}),
) {
	var req t3t5Seedance25SwitchRequest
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

	policy := seedanceroute_setting.WithT3T5Seedance25Enabled(*req.Enabled)
	if err := save(policy); err != nil {
		common.SysLog("update t3t5 seedance25 switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	audit(c, "video_route.t3t5_seedance25_switch", map[string]interface{}{
		"enabled":       *req.Enabled,
		"source_models": seedanceroute_setting.T3T5SourceModels(),
		"target_model":  seedanceroute_setting.T3T5TargetModel,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// appendT3T5Seedance25State 把开关状态追加进管理端状态快照。
//
// 字段一律带 t3t5_seedance25_ 前缀：快照是**扁平**的 gin.H，公用的
// source_model / target_model 已被促销族占着，重名会让前端读到别人的值。
func appendT3T5Seedance25State(state gin.H) {
	state["t3t5_seedance25_enabled"] = seedanceroute_setting.IsT3T5Seedance25Enabled()
	state["t3t5_seedance25_source_models"] = seedanceroute_setting.T3T5SourceModels()
	state["t3t5_seedance25_target_model"] = seedanceroute_setting.T3T5TargetModel
}
