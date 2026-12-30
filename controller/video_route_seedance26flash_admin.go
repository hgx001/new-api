package controller

// seedance-2.6-flash 的「供货方优先 / 关掉留在 MegaAI m1」后台开关（2026-12-29）。
//
// 商品：seedance-2.6-flash 按分辨率分派两条执行链路：
//
//	720P / 1080P → 有赞 z-seedance-2.6（ch17，上游 o-seedance-2.6-flash）
//	480P / 未指定 → MegaAI seedance-2.6-flash-m1（ch33，有赞没有 480P 档）
//
// 开关目标白名单（与后台按钮一一对应）：
//
//	z-seedance-2.6                    有赞主力（默认，720P/1080P）
//	z-seedance-2.6-flash-720p-promo   有赞 720P 特惠兜底（仅 720P；主链路
//	                                  z-seedance-2.6 明确提交失败时自动兜底一次）
//	seedance-2.6-flash-m1             MegaAI m1（关掉有赞时的应急链路）
//
// 有赞停接单（model_accept_orders_disabled）或需要压成本时，运营把目标切到 m1，
// 720P/1080P 也不再有请求发往有赞。计费与展示始终按客户请求的源模型
// seedance-2.6-flash；兜底只发生在提交阶段明确未受理时，不重发已受理任务。
//
// 与「seedance-2.0fast 豆包优先」开关相互独立，不连坐任何其它路由。

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// seedance26FlashYouzanSwitchRequest 用指针区分「没传」与「明确关闭/清空」。
type seedance26FlashYouzanSwitchRequest struct {
	Enabled *bool   `json:"enabled"`
	Target  *string `json:"target"`
}

// SetSeedance26FlashYouzanAdmin 切换「seedance-2.6-flash 供货方优先」。
func SetSeedance26FlashYouzanAdmin(c *gin.Context) {
	var req seedance26FlashYouzanSwitchRequest
	if err := c.ShouldBindJSON(&req); err != nil || (req.Enabled == nil && req.Target == nil) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "enabled or target is required",
		})
		return
	}
	if req.Target != nil {
		raw := strings.TrimSpace(*req.Target)
		if raw != "" && seedanceroute_setting.NormalizeSeedance26FlashTarget(raw) == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "target must be one of " + strings.Join(seedanceroute_setting.Seedance26FlashRouteTargets(), " / "),
			})
			return
		}
	}

	enabled := seedanceroute_setting.IsSeedance26FlashYouzanPreferred()
	target := seedanceroute_setting.Seedance26FlashYouzanTargetModel()
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Target != nil {
		raw := strings.TrimSpace(*req.Target)
		if raw != "" {
			target = raw
		} else if !enabled {
			target = seedanceroute_setting.Seedance26FlashM1Model
		}
	}
	if enabled && target == seedanceroute_setting.Seedance26FlashM1Model {
		target = seedanceroute_setting.Seedance26FlashTargetOptionDefault
	}

	policy := seedanceroute_setting.WithSeedance26FlashYouzanRoute(enabled, target)
	if err := saveRoutePolicy(policy); err != nil {
		common.SysLog("update seedance-2.6-flash youzan switch failed: " + err.Error())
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
		auditParams["target"] = seedanceroute_setting.Seedance26FlashYouzanTargetModel()
	}
	recordManageAudit(c, "video_route.seedance_26_flash_youzan_switch", auditParams)
	common.ApiSuccess(c, doubaoRouteAdminState())
}
