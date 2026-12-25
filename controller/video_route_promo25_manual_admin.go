package controller

// seedance2.5-特惠 手动优先路由的管理接口（2026-12-25）。
//
//	POST /api/video-route/policy/promo25-manual
//	  {"enabled": true, "target": "seedance-2.6-flash-m1"}
//
// 与条件触发卡片不同：本接口直接决定「2.5 特惠的单优先用哪个模型跑」。
// 计费仍按 seedance2.5-特惠（客户请求哪个模型付哪个的钱）。

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

// promo25ManualRouteRequest 是「启停 2.5 特惠手动优先 / 切换优先目标」的请求体。
type promo25ManualRouteRequest struct {
	// Enabled 用指针区分「没传」与「明确关闭」。
	Enabled *bool `json:"enabled"`
	// Target 目标模型（必须在 Promo25ManualTargets 白名单内）。
	// 空串 = 明确清空目标（同时归一关闭开关）。指针区分「没提到」与「清空」。
	Target *string `json:"target"`
}

// SetPromo25ManualRouteAdmin 启停 seedance2.5-特惠 的手动优先路由。
func SetPromo25ManualRouteAdmin(c *gin.Context) {
	setPromo25ManualRouteAdmin(c, saveRoutePolicy, recordManageAudit)
}

func setPromo25ManualRouteAdmin(
	c *gin.Context,
	save func(seedanceroute_setting.Policy) error,
	audit func(*gin.Context, string, map[string]interface{}),
) {
	var req promo25ManualRouteRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request body"})
		return
	}
	if req.Enabled == nil && req.Target == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "enabled or target is required"})
		return
	}

	allowed := seedanceroute_setting.Promo25ManualTargets()
	if req.Target != nil {
		raw := strings.TrimSpace(*req.Target)
		if raw != "" && seedanceroute_setting.NormalizePromo25ManualTarget(raw) == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "target must be one of " + strings.Join(allowed, " / "),
			})
			return
		}
	}

	// 基于 current 克隆：不能清掉同一份 Seedance25TeHuiRoute30s 里的其它路由开关。
	enabled := seedanceroute_setting.IsPromo25ManualEnabled()
	target := seedanceroute_setting.Promo25ManualTargetModel()
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Target != nil {
		target = strings.TrimSpace(*req.Target)
	}
	// 「只打开开关但没配目标」：落到第一个候选（默认目标 seedance-2.6-flash-m1），
	// 不留「开着但没目标」的哑状态。显式传 target:"" 且未同时开开关时才允许清空。
	if enabled && target == "" {
		target = allowed[0]
	}

	policy := seedanceroute_setting.WithPromo25ManualRoute(enabled, target)
	if err := save(policy); err != nil {
		common.SysLog("update promo25 manual route switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	auditParams := map[string]interface{}{}
	if req.Enabled != nil {
		auditParams["enabled"] = *req.Enabled
	}
	if req.Target != nil {
		auditParams["target"] = seedanceroute_setting.Promo25ManualTargetModel()
	}
	audit(c, "video_route.promo25_manual_switch", auditParams)

	state := promo25ManualAdminState()
	if c != nil && state["promo25_manual_enabled"] == true {
		state["promo25_manual_available"] = failoverChannelProbe(c, seedanceroute_setting.Promo25ManualTargetModel())
	}
	common.ApiSuccess(c, state)
}

// promo25ManualAdminState 是本功能的状态片段（合并进统一策略快照）。
func promo25ManualAdminState() gin.H {
	enabled := seedanceroute_setting.IsPromo25ManualEnabled()
	target := seedanceroute_setting.Promo25ManualTargetModel()
	source := seedanceroute_setting.Promo25ManualSourceModel

	note := ""
	if enabled && target != "" {
		note = "打开：" + source + " 优先走 " + target +
			"（不满足目标物理能力的请求自动落回常规路由；计费仍按 " + source + "）"
	} else {
		note = "关闭：按现有自动规则与常驻模型（" +
			seedanceroute_setting.PromoResidentModelFor(source) + "）调度；请求级 " +
			seedanceroute_setting.Promo25ManualRequestField + " 不生效"
	}

	return gin.H{
		"promo25_manual_enabled":        enabled && target != "",
		"promo25_manual_target":         target,
		"promo25_manual_source":         source,
		"promo25_manual_targets":        seedanceroute_setting.Promo25ManualTargets(),
		"promo25_manual_resident_model": seedanceroute_setting.PromoResidentModelFor(source),
		"promo25_manual_note":           note,
		"promo25_manual_request_field":  seedanceroute_setting.Promo25ManualRequestField,
	}
}

// appendPromo25ManualState 把本功能状态合并进策略快照。
func appendPromo25ManualState(state gin.H) {
	for key, value := range promo25ManualAdminState() {
		state[key] = value
	}
}
