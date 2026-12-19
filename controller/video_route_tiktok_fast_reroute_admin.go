package controller

// sd-seedance-2.0fast 手动改派的管理接口（2026-12-19）。
//
//	POST /api/video-route/policy/tiktok-fast-reroute
//	  {"enabled": true, "target": "sd-seedance-2.0mini"}
//
// 与其它路由按钮的区别：那批是**条件触发**（时长/比例/素材满足就自动改派），
// 本接口是**人工选择** —— 运营直接指定「fast 的单改派到哪一档」。
//
// 两条入口并存：本接口的开关是默认目标；客户端还可以在请求体里带
// metadata.route_target 逐单覆盖（见 middleware/seedance_route_tiktok_manual.go）。
// 总开关关掉时请求级参数也不生效 —— 运营必须能一手停掉整条链路。

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

// tiktokFastRerouteSwitchRequest 是「启停手动改派 / 切换目标档」的请求体。
type tiktokFastRerouteSwitchRequest struct {
	// Enabled 是否启用。用指针收：缺字段与「明确要关」必须区分 ——
	// 后者会把 fast 的单放回原链路，不能靠零值猜运营意图。
	Enabled *bool `json:"enabled"`

	// Target 是目标档位：sd-seedance-2.0（标准档）或 sd-seedance-2.0mini（Mini 档）。
	// 空串 = 明确恢复「没有默认目标」。用指针收是为了区分「没提到」与「清空」。
	Target *string `json:"target"`
}

// SetTiktokFastRerouteAdmin 启停 fast 档的手动改派。
func SetTiktokFastRerouteAdmin(c *gin.Context) {
	setTiktokFastRerouteAdmin(c, saveRoutePolicy, recordManageAudit)
}

func setTiktokFastRerouteAdmin(
	c *gin.Context,
	save func(seedanceroute_setting.Policy) error,
	audit func(*gin.Context, string, map[string]interface{}),
) {
	var req tiktokFastRerouteSwitchRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request body"})
		return
	}
	if req.Enabled == nil && req.Target == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "enabled or target is required"})
		return
	}

	// 目标先校验再落库：不在集合里的名字改派过去会被目标渠道 400
	// （客户白等一轮），宁可在这里明确拒绝。
	if req.Target != nil {
		target := strings.TrimSpace(*req.Target)
		if target != "" && seedanceroute_setting.NormalizeTiktokFastRerouteTarget(target) == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "target must be one of " +
					seedanceroute_setting.TiktokFastRerouteTargetStandard + " / " +
					seedanceroute_setting.TiktokFastRerouteTargetMini,
			})
			return
		}
	}

	// 基于 current 克隆后再改：不能从零值 Policy{} 起步，那会清掉其它路由配置。
	enabled := seedanceroute_setting.IsTiktokFastRerouteEnabled()
	target := seedanceroute_setting.TiktokFastRerouteTargetModel()
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Target != nil {
		target = *req.Target
	}
	policy := seedanceroute_setting.WithTiktokFastReroute(enabled, target)
	if err := save(policy); err != nil {
		common.SysLog("update tiktok fast reroute switch failed: " + err.Error())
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
		auditParams["target"] = seedanceroute_setting.TiktokFastRerouteTargetModel()
	}
	audit(c, "video_route.tiktok_fast_reroute_switch", auditParams)

	state := tiktokFastRerouteAdminState()
	if c != nil && state["tiktok_fast_reroute_enabled"] == true {
		state["tiktok_fast_reroute_available"] = failoverChannelProbe(c, seedanceroute_setting.TiktokFastRerouteTargetModel())
	}
	common.ApiSuccess(c, state)
}

// tiktokFastRerouteAdminState 是本功能的状态片段（由 doubaoRouteAdminState 合并）。
func tiktokFastRerouteAdminState() gin.H {
	enabled := seedanceroute_setting.IsTiktokFastRerouteEnabled()
	target := seedanceroute_setting.TiktokFastRerouteTargetModel()
	source := seedanceroute_setting.TiktokFastRerouteSourceModel

	note := ""
	if enabled && target != "" {
		note = "打开：" + source + " 的请求默认改派到 " + target +
			"（4–15 秒、参考图 ≤9、不带参考音视频/首尾帧）；计费仍按 " + source
	} else {
		note = "关闭：" + source + " 的请求留在原链路；请求级 " +
			seedanceroute_setting.TiktokFastRerouteRequestField + " 也不会生效"
	}

	return gin.H{
		"tiktok_fast_reroute_enabled": enabled && target != "",
		"tiktok_fast_reroute_target":  target,
		"tiktok_fast_reroute_source":  source,
		"tiktok_fast_reroute_targets": []string{
			seedanceroute_setting.TiktokFastRerouteTargetStandard,
			seedanceroute_setting.TiktokFastRerouteTargetMini,
		},
		"tiktok_fast_reroute_note":          note,
		"tiktok_fast_reroute_request_field": seedanceroute_setting.TiktokFastRerouteRequestField,
	}
}

// appendTiktokFastRerouteState 把本功能状态合并进策略快照。
func appendTiktokFastRerouteState(state gin.H) {
	for key, value := range tiktokFastRerouteAdminState() {
		state[key] = value
	}
}
