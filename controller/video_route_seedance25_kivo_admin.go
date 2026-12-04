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
	"time"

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
	//
	// ⚠️ 2026-12-04 起 enabled 与下面三个可选项**互不要求**：
	// 只传 max_per_day / min_seconds / max_seconds 就是「只改配置、不动开关」，
	// 卡片上的输入框保存时不需要把开关一起 POST 一遍（那会覆盖别人刚改的状态）。
	Enabled *bool `json:"enabled"`

	// MaxPerDay 每日最多改派多少条（0 = 不限）。
	MaxPerDay *int `json:"max_per_day"`

	// MinSeconds / MaxSeconds 改派时长窗口（秒，闭区间，0 = 该侧不限）。
	MinSeconds *int `json:"min_seconds"`
	MaxSeconds *int `json:"max_seconds"`

	// FlashEnabled 是 kivo 的**第二个目标**开关（T3-seedance-2.5-flash）。
	//
	// 与 Enabled（豆包 seedance-2-5）**互斥**：打开这一个会自动关掉另一个，
	// 反向亦然（setting 层的 With 构造函数保证，接口不需要调用方协调）。
	FlashEnabled *bool `json:"flash_enabled"`

	// FlashMinSeconds / FlashMaxSeconds 是 flash 那一路的时长窗口
	// （秒，闭区间，0 = 该侧不限）。与 MinSeconds / MaxSeconds 各管一条路。
	FlashMinSeconds *int `json:"flash_min_seconds"`
	FlashMaxSeconds *int `json:"flash_max_seconds"`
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
	if req.Enabled == nil && req.MaxPerDay == nil && req.MinSeconds == nil &&
		req.MaxSeconds == nil && req.FlashEnabled == nil &&
		req.FlashMinSeconds == nil && req.FlashMaxSeconds == nil {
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
	if req.FlashMinSeconds != nil && *req.FlashMinSeconds < 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "flash_min_seconds must not be negative",
		})
		return
	}
	if req.FlashMaxSeconds != nil && *req.FlashMaxSeconds < 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "flash_max_seconds must not be negative",
		})
		return
	}

	policy := seedanceroute_setting.Get()
	if req.Enabled != nil {
		// ⚠️ 必须用 Merge 版本（在 policy 副本上改），不能用 WithKivoSeedance25Enabled：
		// 后者从**全局当前值**克隆，会和本请求里的其它字段互相覆盖 ——
		// 例如 {enabled:false, flash_enabled:false} 会把另一路刚关掉的开关还原成开。
		policy = seedanceroute_setting.MergeKivoDoubaoEnabled(policy, *req.Enabled)
		// 手动重新打开 = 运营又给了一批额度：与豆包链路「重新打开计数归零」同口径，
		// 不归零的话昨天接满 10 条的 kivo 今天点开也一单都送不出去。
		if *req.Enabled {
			policy = seedanceroute_setting.MergeKivoQuotaReset(policy, time.Now().Unix())
		}
	}
	if req.MaxPerDay != nil {
		policy = seedanceroute_setting.MergeKivoMaxPerDay(policy, *req.MaxPerDay)
	}
	if req.FlashEnabled != nil {
		policy = seedanceroute_setting.MergeKivoFlashEnabled(policy, *req.FlashEnabled)
	}
	if req.MinSeconds != nil || req.MaxSeconds != nil {
		merged, ok := seedanceroute_setting.MergeKivoSecondsWindow(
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
	if req.FlashMinSeconds != nil || req.FlashMaxSeconds != nil {
		merged, ok := seedanceroute_setting.MergeKivoFlashWindow(
			policy, req.FlashMinSeconds, req.FlashMaxSeconds)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "flash_min_seconds must not be greater than flash_max_seconds",
			})
			return
		}
		policy = merged
	}

	if err := save(policy); err != nil {
		common.SysLog("update seedance25 kivo switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	// 审计记**这次要落库的值**（policy 是合并后的最终结果），不读全局：
	// 读全局的话落库失败也能记出一条看似成功的审计，追溯时对不上。
	audit(c, "video_route.seedance25_kivo_switch", map[string]interface{}{
		"enabled":           policy.Seedance25KivoEnabled,
		"max_per_day":       policy.Seedance25KivoMaxPerDay,
		"min_seconds":       policy.Seedance25KivoMinSeconds,
		"max_seconds":       policy.Seedance25KivoMaxSeconds,
		"flash_enabled":     policy.Seedance25KivoFlashEnabled,
		"flash_min_seconds": policy.Seedance25KivoFlashMinSeconds,
		"flash_max_seconds": policy.Seedance25KivoFlashMaxSeconds,
		"source_models":     seedanceroute_setting.KivoSeedance25SourceModels(),
		"target_model":      seedanceroute_setting.KivoSeedance25TargetModel,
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

	// 配额与时长窗口（2026-12-04）：卡片要显示「今日已送 x/y」与两个输入框的当前值。
	//
	// routed_today 走**推导**（跨周期自动归零），不要读原始字段 ——
	// 原始字段是上一周期的残留，直接显示会让运营以为今天已经送满了。
	now := time.Now().Unix()
	state["seedance25_kivo_max_per_day"] = seedanceroute_setting.KivoSeedance25MaxPerDay()
	state["seedance25_kivo_routed_today"] = seedanceroute_setting.KivoSeedance25RoutedToday(now)
	state["seedance25_kivo_quota_remaining"] = seedanceroute_setting.KivoSeedance25QuotaRemaining(now)
	state["seedance25_kivo_quota_exhausted"] = seedanceroute_setting.KivoSeedance25QuotaExhausted(now)
	state["seedance25_kivo_count_day"] = seedanceroute_setting.KivoSeedance25QuotaDayKey(now)
	state["seedance25_kivo_min_seconds"] = seedanceroute_setting.KivoSeedance25MinSeconds()
	state["seedance25_kivo_flash_enabled"] = seedanceroute_setting.IsKivoSeedance25FlashEnabled()
	state["seedance25_kivo_flash_target_model"] = seedanceroute_setting.KivoSeedance25FlashTargetModel
	state["seedance25_kivo_flash_min_seconds"] = seedanceroute_setting.KivoSeedance25FlashMinSeconds()
	state["seedance25_kivo_flash_max_seconds"] = seedanceroute_setting.KivoSeedance25FlashMaxSeconds()
	state["seedance25_kivo_max_seconds"] = seedanceroute_setting.KivoSeedance25MaxSeconds()
	// 下一次配额恢复的时刻（卡片上写「明日 02:00 恢复」，与豆包额度同一口径）。
	state["seedance25_kivo_quota_reset_at"] = seedanceroute_setting.NextBeijingQuotaReset(now)
}
