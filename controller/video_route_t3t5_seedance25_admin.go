package controller

// 「MegaAI T3-flash / T5 → seedance-2-5」手动改派开关的管理端接口（2026-12-04，
// 2026-12-06 扩出每日条数与时长窗口）。
//
// 与 video_route_wan3_guanwang_xindalu_admin.go 同构：一个开关 = T3-flash/T5
// 这两个对外模型由 MegaAI 还是漫屋（ch20）来跑。
//
// 与万相那两个换货开关不同：**不互斥**。T3-flash/T5 是另一个商品，
// 打开它不影响任何其它开关（Merge 构造函数也只改本组字段）。
//
// 与 kivo 那个接口的关系：结构同构、字段各自独立。两个商品的配额互相独立
// （按次 vs 按秒，成本曲线不同），共用一个计数器会让一边偷另一边的额度。

import (
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// t3t5Seedance25SwitchRequest 是「T3-flash / T5 → seedance-2-5」的请求体。
type t3t5Seedance25SwitchRequest struct {
	// Enabled true = 改派 seedance-2-5；false = 留在 MegaAI 渠道。
	//
	// 用指针收：不传（nil）与显式 false 必须能区分 —— 少写一个字段就把一条
	// 正在跑的改派静默关掉，是最难发现的运维事故。
	//
	// ⚠️ 2026-12-06 起 enabled 与下面三个可选项**互不要求**：
	// 只传 max_per_day / min_seconds / max_seconds 就是「只改配置、不动开关」。
	Enabled *bool `json:"enabled"`

	// MaxPerDay 每日最多改派多少条（0 = 不限）。
	MaxPerDay *int `json:"max_per_day"`

	// MinSeconds / MaxSeconds 改派时长窗口（秒，闭区间，0 = 该侧不限）。
	MinSeconds *int `json:"min_seconds"`
	MaxSeconds *int `json:"max_seconds"`
}

// SetT3T5Seedance25Admin 切换「T3-flash / T5 → seedance-2-5」改派开关与条件。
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
	if req.Enabled == nil && req.MaxPerDay == nil && req.MinSeconds == nil && req.MaxSeconds == nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "enabled is required",
		})
		return
	}
	if req.MaxPerDay != nil && *req.MaxPerDay < 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "max_per_day must not be negative",
		})
		return
	}
	if req.MinSeconds != nil && *req.MinSeconds < 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "min_seconds must not be negative",
		})
		return
	}
	if req.MaxSeconds != nil && *req.MaxSeconds < 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "max_seconds must not be negative",
		})
		return
	}

	// ⚠️ 必须用 Merge 版本（在 policy 副本上改），不能用 WithT3T5Seedance25Enabled：
	// 后者从**全局当前值**克隆，会和本请求里的其它字段互相覆盖 ——
	// 例如 {enabled:true, max_per_day:15} 会把上限那份的开关改动吃掉。
	policy := seedanceroute_setting.Get()
	if req.Enabled != nil {
		policy = seedanceroute_setting.MergeT3T5Seedance25Enabled(policy, *req.Enabled)
		// 手动重新打开 = 运营又给了一批额度：与豆包链路、kivo 同口径，
		// 不归零的话昨天接满 15 条的开关今天点开也一单都送不出去。
		if *req.Enabled {
			policy = seedanceroute_setting.MergeT3T5QuotaReset(policy, time.Now().Unix())
		}
	}
	if req.MaxPerDay != nil {
		policy = seedanceroute_setting.MergeT3T5MaxPerDay(policy, *req.MaxPerDay)
	}
	if req.MinSeconds != nil || req.MaxSeconds != nil {
		merged, ok := seedanceroute_setting.MergeT3T5SecondsWindow(
			policy, req.MinSeconds, req.MaxSeconds)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "min_seconds must not be greater than max_seconds",
			})
			return
		}
		policy = merged
	}

	if err := save(policy); err != nil {
		common.SysLog("update t3t5 seedance25 switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	// 审计记**这次落库的值**（policy 是合并后的最终结果），不读全局：
	// 读全局的话落库失败也能记出一条看似成功的审计，追溯时对不上。
	audit(c, "video_route.t3t5_seedance25_switch", map[string]interface{}{
		"enabled":       policy.T3T5Seedance25Enabled,
		"max_per_day":   policy.T3T5Seedance25MaxPerDay,
		"min_seconds":   policy.T3T5Seedance25MinSeconds,
		"max_seconds":   policy.T3T5Seedance25MaxSeconds,
		"source_models": seedanceroute_setting.T3T5SourceModels(),
		"target_model":  seedanceroute_setting.T3T5TargetModel,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// appendT3T5Seedance25State 把开关状态追加进管理端状态快照。
//
// 字段一律带 t3t5_seedance25_ 前缀：快照是**扁平**的 gin.H，公用的
// source_model / target_model 已被促销族占着，kivo 又占了 seedance25_kivo_
// 前缀，重名会让前端读到别人的值。
func appendT3T5Seedance25State(state gin.H) {
	state["t3t5_seedance25_enabled"] = seedanceroute_setting.IsT3T5Seedance25Enabled()
	state["t3t5_seedance25_source_models"] = seedanceroute_setting.T3T5SourceModels()
	state["t3t5_seedance25_target_model"] = seedanceroute_setting.T3T5TargetModel

	// 配额与时长窗口（2026-12-06）：卡片要显示「今日已送 x/y」与两个输入框的当前值。
	//
	// routed_today 走**推导**（跨周期自动归零），不要读原始字段 ——
	// 原始字段是上一周期的残留，直接显示会让运营以为今天已经送满了。
	now := time.Now().Unix()
	state["t3t5_seedance25_max_per_day"] = seedanceroute_setting.T3T5Seedance25MaxPerDay()
	state["t3t5_seedance25_routed_today"] = seedanceroute_setting.T3T5Seedance25RoutedToday(now)
	state["t3t5_seedance25_quota_remaining"] = seedanceroute_setting.T3T5Seedance25QuotaRemaining(now)
	state["t3t5_seedance25_quota_exhausted"] = seedanceroute_setting.T3T5Seedance25QuotaExhausted(now)
	state["t3t5_seedance25_count_day"] = seedanceroute_setting.T3T5Seedance25QuotaDayKey(now)
	state["t3t5_seedance25_min_seconds"] = seedanceroute_setting.T3T5Seedance25MinSeconds()
	state["t3t5_seedance25_max_seconds"] = seedanceroute_setting.T3T5Seedance25MaxSeconds()
	// 下一次配额恢复的时刻（卡片上写「明日 02:00 恢复」，与豆包额度同一口径）。
	state["t3t5_seedance25_quota_reset_at"] = seedanceroute_setting.NextBeijingQuotaReset(now)
}
