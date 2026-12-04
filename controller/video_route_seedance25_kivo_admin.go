package controller

// 「seedance-2.5-kivo → seedance-2-5」手动改派开关的管理端接口（2026-12-04）。
//
// 与 video_route_t3t5_seedance25_admin.go 同构：一个开关 = kivo 这个对外模型
// 由有赞（ch17）还是漫屋（ch20）来跑。
//
// 与 T3/T5 那个开关不同：源模型、源渠道都不同，只是目标相同 —— **不互斥**，
// 打开它不影响任何其它开关（With 构造函数也只改本字段）。

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// seedance25KivoSwitchRequest 是「kivo → seedance-2-5」开关的请求体。
type seedance25KivoSwitchRequest struct {
	// Enabled true = kivo 的请求改派 seedance-2-5；false = 留在有赞渠道。
	//
	// 用指针收：不传（nil）必须报错，不能默认成 false —— 少写一个字段
	// 会把一条正在跑的真实流量改派静默关掉。
	Enabled *bool `json:"enabled"`
}

// SetSeedance25KivoAdmin 切换「kivo → seedance-2-5」改派开关。
func SetSeedance25KivoAdmin(c *gin.Context) {
	setSeedance25KivoAdmin(c, saveRoutePolicy, recordManageAudit)
}

func setSeedance25KivoAdmin(
	c *gin.Context,
	save func(seedanceroute_setting.Policy) error,
	audit func(*gin.Context, string, map[string]interface{}),
) {
	var req seedance25KivoSwitchRequest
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

	policy := seedanceroute_setting.WithKivoSeedance25Enabled(*req.Enabled)
	if err := save(policy); err != nil {
		common.SysLog("update seedance25 kivo switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	audit(c, "video_route.seedance25_kivo_switch", map[string]interface{}{
		"enabled":       *req.Enabled,
		"source_models": seedanceroute_setting.KivoSeedance25SourceModels(),
		"target_model":  seedanceroute_setting.KivoSeedance25TargetModel,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// appendSeedance25KivoState 把开关状态追加进管理端状态快照。
//
// 字段一律带 seedance25_kivo_ 前缀：快照是**扁平**的 gin.H，公用的
// source_model / target_model 已被促销族占着，重名会让前端读到别人的值。
func appendSeedance25KivoState(state gin.H) {
	state["seedance25_kivo_enabled"] = seedanceroute_setting.IsKivoSeedance25Enabled()
	state["seedance25_kivo_source_models"] = seedanceroute_setting.KivoSeedance25SourceModels()
	state["seedance25_kivo_target_model"] = seedanceroute_setting.KivoSeedance25TargetModel
}
