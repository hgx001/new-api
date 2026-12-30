package controller

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
)

// 条件路由的运维开关：暂停 / 恢复「按时长改派到豆包」这条规则。
//
// 谁在用：客户端（cron_video）账号管理面板里的「标记今日额度已用完」按钮。
// 点一下 = 暂停到**北京时间凌晨 2 点**（上游日额度的真实重置点），
// 到点自动恢复 —— 不需要有人记得回来打开。
//
// 为什么不用「关渠道」实现：目标链路所在的渠道（ch20 漫屋ArcReel）上还挂着
// 另外 7 个与豆包无关的模型（gemini-web-video / Nano Banana Pro / wan2.7-图生 …）。
// 渠道级禁用会把它们一起停掉 —— 客户点了「豆包没额度」，结果连 Nano Banana 都不能用。
// 停路由规则则只影响「30 秒 → 豆包」这一条，其余模型完全不受影响。
//
// 为什么不用 Enabled=false 实现：Enabled 是两条规则的总开关，
// 关掉会把「9:16 → wan3」也一起停。所以用独立的 SecondsRulePausedUntil。

// beijingZone 固定 UTC+8。
//
// 用 FixedZone 而不是 LoadLocation("Asia/Shanghai")：容器镜像里不一定装了 tzdata，
// LoadLocation 会返回错误，届时时间会退化成 UTC，暂停就变成「到 UTC 0 点恢复」
// —— 比北京时间晚 8 小时，等于多停了半天。中国不实行夏令时，固定偏移是准确的。
var beijingZone = time.FixedZone("CST", 8*3600)

// maxDoubaoRoutePauseDuration 单次暂停的上限。
//
// 防手滑：客户端传一个离谱的时间戳（比如把毫秒当秒传）会把路由停几十年，
// 而这种故障**没有任何报错**，只会悄悄长期跑在更贵的链路上。
const maxDoubaoRoutePauseDuration = 30 * 24 * time.Hour

// nextBeijingMidnight 返回「严格晚于 now 的下一个北京时间 0 点」。
//
// 真正的计算在 setting 包（额度探针也要用同一份，两处各写一份必然会漂）。
// 这里只做 time.Time 包装，供 controller 内部与既有测试使用。
func nextBeijingMidnight(now time.Time) time.Time {
	return time.Unix(seedanceroute_setting.NextBeijingMidnight(now.Unix()), 0).In(beijingZone)
}

// nextBeijingQuotaReset 返回「严格晚于 now 的下一个北京时间凌晨 2 点」。
//
// 这是**默认截止时间**的唯一口径：上游日额度在凌晨 2 点才重置，
// 路由的恢复时间必须对齐这个点。早一点恢复 → 撞「额度还没重置」的失败；
// 晚一点恢复 → 白白多付贵链路的差价。
//
// 真正的计算在 setting 包，这里只做 time.Time 包装。
func nextBeijingQuotaReset(now time.Time) time.Time {
	return time.Unix(seedanceroute_setting.NextBeijingQuotaReset(now.Unix()), 0).In(beijingZone)
}

// parsePauseUntil 解析暂停请求，返回最终的截止时间。
//
// 抽成纯函数是为了能直接测边界：过去的时间戳必须拒绝（静默接受会得到
// 「看起来成功但完全没暂停」的结果），超 30 天的也必须拒绝（把毫秒当秒
// 传会把路由停几十年，而且没有任何报错）。
func parsePauseUntil(req pauseDoubaoRouteRequest, now time.Time) (int64, error) {
	until := req.Until
	if until <= 0 {
		// 不传 = 下一个北京时间凌晨 2 点（上游日额度的真实重置点），
		// 对应「今天额度用完了，等它重置」这个最常见的场景。
		until = nextBeijingQuotaReset(now).Unix()
	}
	if until <= now.Unix() {
		return 0, errors.New("until must be in the future")
	}
	if time.Duration(until-now.Unix())*time.Second > maxDoubaoRoutePauseDuration {
		return 0, errors.New("until is too far in the future (max 30 days)")
	}
	return until, nil
}

// pauseDoubaoRouteRequest 是暂停请求体。整个 body 可以省略。
type pauseDoubaoRouteRequest struct {
	// Until 暂停截止时间（Unix 秒）。0 或缺省 = 北京时间凌晨 2 点。
	Until int64 `json:"until"`
}

// PauseDoubaoRoute 暂停「按时长改派到豆包」这条规则（共享密钥通道，给客户端用）。
//
// 幂等：重复调用只是把截止时间往后推，不会出错。
func PauseDoubaoRoute(c *gin.Context) {
	pauseDoubaoRoute(c, "maintenance_key", doubaoRouteState)
}

// PauseDoubaoRouteAdmin 与 PauseDoubaoRoute 同一实现，只是鉴权与审计来源不同。
//
// 为什么要两个入口：客户端安装包里只有单用途共享密钥（不可能塞管理员凭据），
// 而管理后台是登录态。逻辑只有一份，鉴权和审计来源由包装层区分。
func PauseDoubaoRouteAdmin(c *gin.Context) {
	pauseDoubaoRoute(c, "admin", doubaoRouteAdminState)
}

func pauseDoubaoRoute(c *gin.Context, source string, state func() gin.H) {
	var req pauseDoubaoRouteRequest
	// body 允许为空（客户端通常什么都不传，让服务端算凌晨 2 点的额度重置点）。
	// io.EOF 表示「没有 body」，不是错误；其它解析错误要明确报出来，不能猜。
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid request body",
		})
		return
	}

	until, err := parsePauseUntil(req, time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	if err := saveDoubaoRoutePause(until); err != nil {
		common.SysLog("pause doubao route failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	recordManageAudit(c, "video_route.doubao_pause", map[string]interface{}{
		"paused_until": until,
		"source":       source,
	})
	common.ApiSuccess(c, state())
}

// ResumeDoubaoRoute 取消暂停，立刻恢复「按时长改派到豆包」（共享密钥通道）。
func ResumeDoubaoRoute(c *gin.Context) {
	resumeDoubaoRoute(c, "maintenance_key", doubaoRouteState)
}

// ResumeDoubaoRouteAdmin 是管理后台用的恢复入口（登录态）。
func ResumeDoubaoRouteAdmin(c *gin.Context) {
	resumeDoubaoRoute(c, "admin", doubaoRouteAdminState)
}

func resumeDoubaoRoute(c *gin.Context, source string, state func() gin.H) {
	if err := saveDoubaoRoutePause(0); err != nil {
		common.SysLog("resume doubao route failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	recordManageAudit(c, "video_route.doubao_resume", map[string]interface{}{
		"source": source,
	})
	common.ApiSuccess(c, state())
}

// GetDoubaoRouteMaintenance 查询当前状态（暂停到什么时候、三条规则各自是否生效）。
func GetDoubaoRouteMaintenance(c *gin.Context) {
	common.ApiSuccess(c, doubaoRouteState())
}

// GetDoubaoRouteAdmin 是管理后台用的状态查询：在客户端那份字段之上，
// 补上「谁停的、为什么停、改派规则本身长什么样」。
func GetDoubaoRouteAdmin(c *gin.Context) {
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// saveDoubaoRoutePause 把暂停截止时间写进 option 并落库。
//
// 走 model.UpdateOption 而不是直接改 setting 包的内存状态：UpdateOption 会
// 先写库、再经 updateOptionMap 分发到 UpdateFromJSONString。少任何一步都会
// 出现「接口返回成功但重启后失效」或「内存改了库没改」的不一致。
//
// until=0 表示恢复。
func saveDoubaoRoutePause(until int64) error {
	// 用 WithManualPause 而不是 WithSecondsRulePausedUntil：要把来源标成
	// manual，自动探针才不会覆盖管理员手动设的截止时间（见 quota.go）。
	return saveRoutePolicy(seedanceroute_setting.WithManualPause(until))
}

// saveRoutePolicy 把一份策略写回 option（先库后内存，见 UpdateOption 的分发链）。
func saveRoutePolicy(policy seedanceroute_setting.Policy) error {
	raw, err := common.Marshal(policy)
	if err != nil {
		return err
	}
	return model.UpdateOption(seedanceroute_setting.OptionKey, string(raw))
}

// sourceSwitchRequest 是「按源模型开关改派」的请求体。
type sourceSwitchRequest struct {
	// SourceModel 源模型对外名，如 seedance2.5-活动。
	SourceModel string `json:"source_model"`
	// Enabled 是否允许该源模型的按时长改派（30 秒 / 超长提示词 → 豆包）。
	//
	// 用指针收：不传这个字段（nil）时必须报错，不能默认成 false ——
	// 「少写一个字段」与「明确要关掉」导致的后果完全不同（前者会让运营
	// 以为自己没动过配置，后者是主动停掉一条赚钱的调度）。
	Enabled *bool `json:"enabled"`
}

// SetSourceSecondsRuleAdmin 单独开关「某个源模型的按时长改派」。
//
// 为什么需要：促销族的两个成员经营口径不同 —— 母本（按秒 ¥0.20/s）改派豆包
// 是赚差价，活动版（按次 ¥4.5/次）改派豆包每单倒贴。全局暂停一停就是两个一起停，
// 运营要的是「只停活动版」。
//
// 与暂停的关系：全局暂停（/policy/pause）优先。豆包真没额度时，
// 把某个源模型开关打开也跑不通，所以暂停期内一律不生效。
func SetSourceSecondsRuleAdmin(c *gin.Context) {
	var req sourceSwitchRequest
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

	policy, err := seedanceroute_setting.WithSourceSecondsRuleEnabled(req.SourceModel, *req.Enabled)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if err := saveRoutePolicy(policy); err != nil {
		common.SysLog("update source route switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	recordManageAudit(c, "video_route.source_switch", map[string]interface{}{
		"source_model": req.SourceModel,
		"enabled":      *req.Enabled,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// doubaoLinkSwitchRequest 是豆包链路开关的请求体。
type doubaoLinkSwitchRequest struct {
	// Enabled true = 豆包可用（超时长请求改派豆包）；false = 豆包不可用。
	//
	// 用指针收：不传（nil）必须报错，不能默认成 false —— 少写一个字段
	// 会把豆包链路静默关掉（与 sourceSwitchRequest 同款理由）。
	Enabled *bool `json:"enabled"`
}

// doubaoLinkMaxTasksRequest 是「豆包链路接单上限」的请求体。
type doubaoLinkMaxTasksRequest struct {
	// MaxTasks 最多接多少单。0 = 不限。
	//
	// 用指针收：不传（nil）必须报错 —— 默认成 0 相当于「悄悄取消限额」，
	// 运营以为设了 3、实际不限量。
	MaxTasks *int `json:"max_tasks"`
}

// SetDoubaoLinkMaxTasksAdmin 设置「豆包链路最多接多少单」。
//
// 语义（2026-11-13 老板定）：豆包链路上游给的是运营自己掌握的一小批额度，
// 运营说「这批只接 3 单」→ 豆包链路接满 3 单自动关闭（后续请求落备胎班车），
// 运营手动再打开时又来 3 单。
//
// ⚠️ **设置上限会把接单计数清零**：运营「设成 3」= 「给一批新的 3 单额度」。
// 不清零的话，上一轮已接 3 单、重新设成 3 单后剩余是 0 —— 一单都接不到，
// 运营会以为设置没生效。
//
// 上限 0 = 不限：链路必须恢复接单（不能停在「已关闭」态）。
func SetDoubaoLinkMaxTasksAdmin(c *gin.Context) {
	setDoubaoLinkMaxTasksAdmin(c, saveRoutePolicy, recordManageAudit)
}

// setDoubaoLinkMaxTasksAdmin 是唯一实现。
//
// save / audit 显式注入而不是写死：审计日志要落库，controller 单测环境
// 没有 DB，写死就只能测到「panic」而不是「校验失败返回 400」。
// 与 setSecondsRuleRatioGateAdmin 同口径。
func setDoubaoLinkMaxTasksAdmin(
	c *gin.Context,
	save func(seedanceroute_setting.Policy) error,
	audit func(*gin.Context, string, map[string]interface{}),
) {
	var req doubaoLinkMaxTasksRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid request body",
		})
		return
	}
	if req.MaxTasks == nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "max_tasks is required",
		})
		return
	}
	if *req.MaxTasks < 0 {
		// 负数会让「剩余 = 上限 - 已接」算成比上限还多，运营会以为额度变多了。
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "max_tasks must not be negative",
		})
		return
	}

	policy := seedanceroute_setting.WithDoubaoLinkMaxTasks(*req.MaxTasks)
	// 新一批额度：计数归零。
	policy.DoubaoLinkAcceptedTasks = 0
	// 上一轮若是「限额已满」而链路处于关闭态，新额度给了必须能接单。
	//
	// ⚠️ 但**不清**人工关闭的截止时间：人工关闭是独立意图（今天不接豆包了），
	// 不该被「改上限」顺带解除。限额满员导致的关闭则由计数归零自然解除
	// （doubaoLinkOff 的判定是「计数 >= 上限」，计数归零即不再满）。
	if err := save(policy); err != nil {
		common.SysLog("update doubao link max tasks failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	audit(c, "video_route.doubao_link_max_tasks", map[string]interface{}{
		"max_tasks": *req.MaxTasks,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// SetDoubaoLinkAdmin 切换豆包链路开关 —— 运营唯一的豆包开关（一个开关 = 豆包通不通）。
//
//   - 关闭：规则一对所有源模型停用（特惠/活动留在常驻链路）+ 故障转移强制生效
//     （seedance-2-5 全部改派班车），截止到下一个北京时间凌晨 2 点自动恢复 ——
//     豆包额度按天在凌晨 2 点重置，到点开关自己弹回开启；
//   - 开启：立即恢复，并清掉旧式人工标记（开关接管后是唯一事实源）。
//
// 额度探针的 auto 标记/自动暂停保留：人工开关不能覆盖真实额度状态。
func SetDoubaoLinkAdmin(c *gin.Context) {
	var req doubaoLinkSwitchRequest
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

	policy := seedanceroute_setting.WithDoubaoLinkEnabled(*req.Enabled)
	if err := saveRoutePolicy(policy); err != nil {
		common.SysLog("update doubao link switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	recordManageAudit(c, "video_route.doubao_link_switch", map[string]interface{}{
		"enabled":               *req.Enabled,
		"doubao_link_off_until": policy.DoubaoLinkOffUntil,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// shortLinkSwitchRequest 是规则六（短时长分流）链路开关的请求体。
type shortLinkSwitchRequest struct {
	// Enabled true = 短请求路由到心笔内链；false = 不路由，走原链路。
	//
	// 用指针收：不传（nil）必须报错，不能默认成 false —— 少写一个字段
	// 会把心笔分流静默关掉（与 doubaoLinkSwitchRequest 同款理由）。
	Enabled *bool `json:"enabled"`
}

// SetShortLinkAdmin 切换规则六（短时长分流）的全局链路开关 ——
// 与豆包链路开关同款语义：一个开关 = 心笔内链通不通。
//
//   - 开启：≤阈值（short_trigger_seconds，默认 10 秒）的短请求改派到
//     short_target_model（wan3.0-720p-特惠-内链）；
//   - 关闭：规则六对所有源模型停用，短请求走原链路（源模型自己的常驻渠道）。
//
// 与豆包开关的差异：心笔内链没有按天重置的日额度，所以没有自动恢复时间、
// 没有接单计数、不强制故障转移 —— 纯手动开关，开了就恢复、关了就停。
func SetShortLinkAdmin(c *gin.Context) {
	var req shortLinkSwitchRequest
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

	policy := seedanceroute_setting.WithShortLinkEnabled(*req.Enabled)
	if err := saveRoutePolicy(policy); err != nil {
		common.SysLog("update short link switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	recordManageAudit(c, "video_route.short_link_switch", map[string]interface{}{
		"enabled": *req.Enabled,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// shortYouzanSwitchRequest 是规则六「有赞标准版兜底」开关的请求体。
type shortYouzanSwitchRequest struct {
	// Enabled true = 心笔接不住时短请求改派 wan3.0-video；false = 不兜底。
	//
	// 用指针收：不传（nil）必须报错，不能默认成 false —— 少写一个字段
	// 会把兜底静默关掉（与 shortLinkSwitchRequest 同款理由）。
	Enabled *bool `json:"enabled"`
}

// SetShortYouzanLinkAdmin 切换规则六「有赞标准版兜底」开关（2026-11-14）。
//
//   - 开启：心笔内链接不住（关闭 / 无可用渠道 / 契约不兼容）时，
//     ≤阈值的短请求改派 wan3.0-video（有赞标准版，同一 adaptor）；
//   - 关闭（默认）：不兜底，短请求走原链路。
//
// 优先级：心笔内链开关 > 本开关；两个都关闭 = 不路由。
func SetShortYouzanLinkAdmin(c *gin.Context) {
	var req shortYouzanSwitchRequest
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

	policy := seedanceroute_setting.WithShortYouzanEnabled(*req.Enabled)
	if err := saveRoutePolicy(policy); err != nil {
		common.SysLog("update short youzan link switch failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to save route policy",
		})
		return
	}

	recordManageAudit(c, "video_route.short_youzan_link_switch", map[string]interface{}{
		"enabled": *req.Enabled,
	})
	common.ApiSuccess(c, doubaoRouteAdminState())
}

// doubaoRouteState 是给客户端看的当前状态。
//
// 字段命名刻意直白：客户端要用 paused 决定按钮显示「已暂停/暂停」，
// 用 paused_until_text 直接展示给人看（不让客户端自己算时区）。
func doubaoRouteState() gin.H {
	until := seedanceroute_setting.SecondsRulePausedUntil()
	state := gin.H{
		"paused":               seedanceroute_setting.IsSecondsRulePaused(),
		"paused_until":         until,
		"seconds_rule_enabled": seedanceroute_setting.IsEnabled(),
		"ratio_rule_enabled":   seedanceroute_setting.IsRatioRouteEnabled(),
		"frames_rule_enabled":  seedanceroute_setting.IsFramesRouteEnabled(),
	}
	if until > 0 {
		state["paused_until_text"] = time.Unix(until, 0).In(beijingZone).Format("2006-01-02 15:04:05")
	} else {
		state["paused_until_text"] = ""
	}
	return state
}

// doubaoRouteAdminState 是管理后台用的状态：客户端那份字段 + 暂停来源/原因 +
// 改派规则本身。
//
// 为什么要带上规则配置：后台按钮旁边必须能读出「改派的是什么」
// （谁 → 谁、什么条件触发）。只给一个 paused 布尔值，运营看到的是一个
// 没有主语的开关 —— 不敢按，也不知道按了影响哪些请求。
func doubaoRouteAdminState() gin.H {
	policy := seedanceroute_setting.Get()
	state := doubaoRouteState()
	state["pause_source"] = policy.PauseSource
	state["pause_reason"] = policy.PauseReason
	state["source_model"] = policy.SourceModel
	state["target_model"] = policy.TargetModel
	// 规则一 2026-11-20 起不再按秒数卡阈值，但 trigger_seconds 仍是
	// 「规则一配全了没有」的哨兵（见 secondsRuleConfiguredFor），照旧下发。
	state["trigger_seconds"] = policy.TriggerSeconds
	// 按源模型的时长下界（2026-11-23）：配了 seconds_trigger_seconds 的源模型
	// （特惠 = 15 秒）只有「超过该值」才改派豆包。豆包卡的文案必须读它，
	// 否则会写着「不带参考音视频全量改派」而实际只有 >15 秒的量过去。
	state["seconds_trigger_seconds"] = seedanceroute_setting.PrimarySourceTriggerSeconds()
	// 规则一的历史比例闸门不再下发（2026-11-20 该条件已下线）：
	// 判定函数已删除，前端也没有读它的地方，继续下发只会让下一个人
	// 以为「9:16 还在起作用」。配置里的值仍保留，只做兼容读取。
	state["ratio_target_model"] = policy.RatioTargetModel
	state["trigger_ratio"] = policy.TriggerRatio
	state["frames_target_model"] = policy.FramesTargetModel
	// seedance-2.0fast 的「豆包优先 / 关掉直走 m1」开关（2026-12-22）。
	// 前端要显示「现在优先用豆包还是已经切到 m1」以及两条链路的模型名。
	state["seedance_20_fast_doubao_enabled"] = seedanceroute_setting.IsSeedance20FastDoubaoPreferred()
	state["seedance_20_fast_model"] = seedanceroute_setting.Seedance20FastDoubaoModel
	state["seedance_20_fast_m1_model"] = seedanceroute_setting.Seedance20FastM1FallbackModel
	// 2.0 标准版同一套设计（2026-12-22「同样的」）：独立开关、独立兜底目标。
	state["seedance_20_std_doubao_enabled"] = seedanceroute_setting.IsSeedance20StdDoubaoPreferred()
	state["seedance_20_std_model"] = seedanceroute_setting.Seedance20StdDoubaoModel
	state["seedance_20_std_m1_model"] = seedanceroute_setting.Seedance20StdM1FallbackModel
	// seedance-2.6-flash 的「有赞优先 / 关掉留在 MegaAI m1」开关（2026-12-29）。
	state["seedance_26_flash_youzan_enabled"] = seedanceroute_setting.IsSeedance26FlashYouzanPreferred()
	state["seedance_26_flash_model"] = seedanceroute_setting.Seedance26FlashModel
	state["seedance_26_flash_youzan_model"] = seedanceroute_setting.Seedance26FlashYouzanPrimaryModel
	state["seedance_26_flash_youzan_target"] = seedanceroute_setting.Seedance26FlashYouzanTargetModel()
	state["seedance_26_flash_youzan_targets"] = seedanceroute_setting.Seedance26FlashRouteTargets()
	state["seedance_26_flash_m1_model"] = seedanceroute_setting.Seedance26FlashM1Model
	// 规则六（短时长分流）的全局链路开关：与豆包链路开关同款展示口径，
	// 运营要能读出「开/关」「改派到谁」「阈值几秒」。
	state["short_link_enabled"] = seedanceroute_setting.IsShortLinkEnabled()
	state["short_target_model"] = policy.ShortTargetModel
	state["short_trigger_seconds"] = policy.ShortTriggerSecondsOrDefault()
	// 规则六的有赞标准版兜底开关（2026-11-14）：与心笔开关并列展示，
	// 运营要能看出「两个按钮都开时心笔优先」。
	state["short_youzan_enabled"] = seedanceroute_setting.IsShortYouzanEnabled()
	state["short_youzan_target_model"] = seedanceroute_setting.DefaultShortYouzanTargetModel
	// 规则六两个短时长出口的**分界线**（秒）：< 该值走 CapCut 满血档，
	// ≥ 该值走有赞标准版。
	//
	// 为什么要透出给前端：两个开关的界面文案必须写出「各自接哪一段秒数」，
	// 否则运营看到「≤10 秒」的短请求有两个按钮亮着，会以为两个都在跑同一批单。
	// 前端硬编码一份 10 迟早会与后端漂（改阈值时只改一处），所以由后端给值。
	state["short_capcut_min_seconds"] = seedanceroute_setting.ShortCapcutMinSeconds
	// 按源模型的改派开关：运营要知道「现在哪个模型被单独关掉了」。
	// 只给公共 target_model 不够 —— 两个源模型的目标可以不同。
	state["source_switches"] = seedanceroute_setting.SourceSwitchStates()
	// 豆包链路开关：合并卡片要显示「开/关」与「关到几点自动恢复」。
	off := seedanceroute_setting.IsDoubaoLinkOff()
	state["doubao_link_off"] = off
	state["doubao_link_off_until"] = policy.DoubaoLinkOffUntil
	// 关闭原因：区分「人工关（有自动恢复时间）」与「限额满（要等人再打开）」。
	offReason := seedanceroute_setting.DoubaoLinkOffReason()
	state["doubao_link_off_reason"] = offReason
	// 恢复文案只属于**人工关闭**。
	//
	// ⚠️ 限额关闭（接满 N 单）**不能**带这个文案：那批额度发完了，要等人手动再发，
	// 没有「到点自动恢复」。挂上 1970 年的until 会让运营以为「早就该恢复了」。
	//
	// 用 off_reason 判断而不是自己再推一遍 —— 原因与文案必须同源，
	// 两处各判一次迟早会漂（前一轮就漂过一次）。
	if offReason == seedanceroute_setting.DoubaoLinkOffReasonManual {
		state["doubao_link_off_until_text"] = time.Unix(policy.DoubaoLinkOffUntil, 0).In(beijingZone).Format("2006-01-02 15:04:05")
	}
	// 接单上限（2026-11-13 老板定）：运营要能读出「这批额度还剩几单」。
	//
	// 三个数一起给：上限、已接、剩余。少任何一个，运营都得自己做减法 ——
	// 而「剩余」正是决定「要不要再给一批」的唯一依据。
	state["doubao_link_max_tasks"] = seedanceroute_setting.DoubaoLinkMaxTasks()
	state["doubao_link_accepted_tasks"] = seedanceroute_setting.DoubaoLinkAcceptedTasks()
	state["doubao_link_remaining"] = seedanceroute_setting.DoubaoLinkRemaining()
	// 关闭原因：区分「人工关（有自动恢复时间）」与「限额满（要等人再打开）」。
	state["doubao_link_off_reason"] = seedanceroute_setting.DoubaoLinkOffReason()
	// 规则七（电商内容）与规则六第三分支（CapCut 满血档）的状态：
	// 字段较多，单独一个函数追加（见 controller/video_route_ecommerce_admin.go）。
	appendEcommerceRouteState(state)
	// 规则八（全量兜底 → cp-seedance-2.5）的状态：
	// 独立成函数，理由同规则七（见 controller/video_route_total_fallback_admin.go）。
	appendTotalFallbackState(state)
	// 万相官网 → 客美 tj 的手动换货开关（2026-11-19）：
	// 与上面那批促销族规则不同族，状态单算（见 controller/video_route_wan3_guanwang_tj_admin.go）。
	appendWan3GuanwangTjState(state)
	// 万相官网 → wan3-新大陆 的手动换货开关（2026-11-27，与客美开关互斥）。
	appendWan3GuanwangXindaluState(state)
	// 带参考视频的万相请求 → hk-wan3（2026-11-20，默认开启）。
	appendWan3RefVideoHkState(state)
	// hk-wan3 → 客美 tj 的手动换货开关（2026-11-22，默认关闭）。
	appendWan3HkWan3TjState(state)
	// MegaAI T3/T5 → seedance-2-5 的手动改派开关（2026-12-04，默认关闭）。
	// 与万相那两个换货开关不互斥：那是另一个商品。
	appendT3T5Seedance25State(state)
	// seedance-2.5-kivo → seedance-2-5 的手动改派开关（2026-12-04，默认关闭）。
	// 与 T3/T5 开关只共用目标模型，源商品/源渠道不同，两个按钮互不连坐。
	appendSeedance25KivoState(state)
	// 促销族自营短档（≤15 秒 + 9:16 → sd-seedance-2.0fast，2026-11-23）。
	appendPromoShortOwnState(state)
	// 促销族满血档（≤15 秒 → seedance-2-0，2026-11-25）：与自营短档三选一互斥。
	appendPromoShortFullState(state)
	// sd-seedance-2.0fast 手动改派（2026-12-19）：人工选择目标档，
	// 与上面那批条件触发规则不同族，状态单算。
	appendTiktokFastRerouteState(state)
	// seedance2.5-特惠 手动优先路由（2026-12-25）：独立开关与目标集合。
	appendPromo25ManualState(state)
	state["updated_at"] = policy.UpdatedAt
	return state
}
