package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
)

// applyExplicitLogTextFilter 给日志的文本列加过滤条件。
//
// 2026-11-01 起统一 TrimSpace：前端筛选框不会自动去空格，从别处粘贴
// 「seedance2.5-特惠 」「 seedance2.5-特惠」这种带首尾空格的值时，
// 等值匹配一条都命中不了 —— 用户看到「未查询到日志」，但数据其实在库里
// （线上实例：同一个模型名带一个前导空格，命中 0 条；去掉空格命中 4 条）。
//
// 只做 trim，不改匹配语义：带 % 走通配，不带 % 走等值。
func applyExplicitLogTextFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return tx, nil
	}
	if strings.Contains(value, "%") {
		condition, pattern, err := buildLogLikeCondition(column, value)
		if err != nil {
			return nil, err
		}
		return tx.Where(condition, pattern), nil
	}
	return tx.Where(column+" = ?", value), nil
}

// applyLogModelNameFilter 是模型名专用的过滤：按「包含」匹配。
//
// 为什么模型名要单独一套：模型名普遍是长串（wan3.0-video-prime、
// seedance2.5-特惠），筛选框是自由文本输入而不是下拉，让用户逐字敲全名
// 才查得到不现实 —— 敲「seedance」应当看到所有 seedance 系模型。
//
// 与等值匹配的关系：全名是自身的子串，所以「输全名」的结果与等值完全一致，
// 不会改变既有用法；只有「输一部分」才会多出结果，这正是搜索该有的行为。
//
// 带 % 时仍按高级通配处理（与其它文本列口径一致，且沿用同一套
// 「连续 %% 拒绝 / 最多 2 个 %」校验）。
//
// 列表（GetAllLogs / GetUserLogs）与统计（SumUsedQuota）必须共用本函数，
// 否则会出现「列表 3 条、统计 0 元」这种对不上的现象。
func applyLogModelNameFilter(tx *gorm.DB, modelName string) (*gorm.DB, error) {
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return tx, nil
	}
	// 列名统一带表前缀：GetAllLogs / GetUserLogs / SumUsedQuota 三处查询都以
	// logs 为唯一表，带前缀在 SQLite / Postgres / ClickHouse 上都成立。
	if strings.Contains(modelName, "%") {
		return applyExplicitLogTextFilter(tx, "logs.model_name", modelName)
	}
	return applyLogContainsFilter(tx, "logs.model_name", modelName)
}

// applyLogContainsFilter 把值包成 %value% 的包含匹配。
//
// 转义规则跟通配模式保持一致（! 为 ESCAPE 字符，_ 需要转义），
// 只是两端的 % 由我们补，而不是让用户手写。
func applyLogContainsFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pattern := "%" + escapeClickHouseLikeLiteral(value) + "%"
		return tx.Where(column+" LIKE ?", pattern), nil
	}
	pattern := "%" + escapeLikeLiteral(value) + "%"
	return tx.Where(column+" LIKE ? ESCAPE '!'", pattern), nil
}

// escapeLikeLiteral 转义 LIKE 里对字面量有特殊含义的字符（! 为 ESCAPE 字符）。
func escapeLikeLiteral(input string) string {
	input = strings.ReplaceAll(input, "!", "!!")
	input = strings.ReplaceAll(input, "_", "!_")
	return input
}

// escapeClickHouseLikeLiteral 同 escapeLikeLiteral，但 ClickHouse 用反斜杠做 ESCAPE。
func escapeClickHouseLikeLiteral(input string) string {
	input = strings.ReplaceAll(input, `\`, `\\`)
	input = strings.ReplaceAll(input, `_`, `\_`)
	return input
}

func buildLogLikeCondition(column string, value string) (string, string, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pattern, err := sanitizeClickHouseLikePattern(value)
		if err != nil {
			return "", "", err
		}
		return column + " LIKE ?", pattern, nil
	}

	pattern, err := sanitizeLikePattern(value)
	if err != nil {
		return "", "", err
	}
	return column + " LIKE ? ESCAPE '!'", pattern, nil
}

func sanitizeClickHouseLikePattern(input string) (string, error) {
	input = strings.ReplaceAll(input, `\`, `\\`)
	input = strings.ReplaceAll(input, `_`, `\_`)

	if err := validateLikePattern(input); err != nil {
		return "", err
	}
	return input, nil
}

type Log struct {
	Id                int    `json:"id" gorm:"index:idx_created_at_id,priority:2;index:idx_user_id_id,priority:2"`
	UserId            int    `json:"user_id" gorm:"index;index:idx_user_id_id,priority:1"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint;index:idx_created_at_id,priority:1;index:idx_created_at_type"`
	Type              int    `json:"type" gorm:"index:idx_created_at_type"`
	Content           string `json:"content"`
	Username          string `json:"username" gorm:"index;index:index_username_model_name,priority:2;default:''"`
	TokenName         string `json:"token_name" gorm:"index;default:''"`
	ModelName         string `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota             int    `json:"quota" gorm:"default:0"`
	PromptTokens      int    `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens  int    `json:"completion_tokens" gorm:"default:0"`
	UseTime           int    `json:"use_time" gorm:"default:0"`
	// TaskDuration 是**任务类**请求的真实完成时长（秒），0 = 不适用或未回填。
	//
	// 为什么要有它：use_time 对任务类请求记的是**提交往返**耗时
	//（消费日志在提交那一刻就写了，那时上游只回了「已受理」），
	// 生产实测普遍是 2.0s —— 用户看到会以为视频 2 秒就生成了，
	// 而实际上游要跑 1~3 分钟。真实时长只在轮询收敛（任务变终态）时存在，
	// 那时 task.FinishTime 已落库，于是回写到提交时写的这条日志上。
	//
	// 语义：FinishTime - SubmitTime，只在任务进终态时回填一次；
	// 文本类请求恒为 0。
	TaskDuration      int    `json:"task_duration" gorm:"default:0"`
	IsStream          bool   `json:"is_stream"`
	ChannelId         int    `json:"channel" gorm:"index"`
	ChannelName       string `json:"channel_name" gorm:"->"`
	TokenId           int    `json:"token_id" gorm:"default:0;index"`
	Group             string `json:"group" gorm:"index"`
	Ip                string `json:"ip" gorm:"index;default:''"`
	RequestId         string `json:"request_id,omitempty" gorm:"type:varchar(64);index:idx_logs_request_id;default:''"`
	UpstreamRequestId string `json:"upstream_request_id,omitempty" gorm:"type:varchar(128);index:idx_logs_upstream_request_id;default:''"`
	// TaskId 是本站公开任务号（task_xxx），任务类请求才有。
	//
	// 它是「提交时写的消费日志」与「任务终态」之间的关联键：
	// 提交时只知道 task id，任务跑完才知道真实耗时，
	// 靠这一列把两者对上（用 other 里的 JSON 做 LIKE 匹配既慢又脆）。
	//
	// 这是**本站自己的**任务号，客户能看到（他本来就在用这个 ID 查任务），
	// 与「上游任务号」不是一回事 —— 后者属于渠道痕迹，客户侧要清掉。
	TaskId            string `json:"task_id,omitempty" gorm:"type:varchar(191);index:idx_logs_task_id;default:''"`
	Other             string `json:"other"`
}

// don't use iota, avoid change log type value
const (
	LogTypeUnknown = 0
	LogTypeTopup   = 1
	LogTypeConsume = 2
	LogTypeManage  = 3
	LogTypeSystem  = 4
	LogTypeError   = 5
	LogTypeRefund  = 6
	LogTypeLogin   = 7
)

func ensureLogRequestId(log *Log) {
	if log != nil && log.RequestId == "" {
		log.RequestId = common.NewRequestId()
	}
}

func createLog(log *Log) error {
	ensureLogRequestId(log)
	return LOG_DB.Create(log).Error
}

// UpdateLogTaskDuration 把任务真实完成时长回填到提交时写的那条消费日志上。
//
// 关联键是 logs.task_id 列 —— 提交链路（LogTaskConsumption）会把它写进去，
// 任务终态收敛时再用同一个 task_id 找回这条日志。
//
// 幂等：WHERE 里带了 `task_duration = 0`，所以重复调用不会覆盖已有值，
// 也不会把时长累加。多个实例同时轮询到同一任务时，只有一次会真正生效。
//
// 没找到日志不算错误：老任务、日志被清理、日志库与主库分离都可能找不到，
// 这时候直接返回，绝不能因为「统计耗时」而打断任务主链路。
func UpdateLogTaskDuration(taskID string, durationSeconds int) error {
	if taskID == "" || durationSeconds <= 0 {
		return nil
	}
	tx := LOG_DB.Model(&Log{}).
		Where("task_id = ?", taskID).
		Where("task_duration = 0")
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse 上 GORM 的 Update 会走 mutation，列名映射保持一致。
		tx = tx.Updates(map[string]interface{}{"task_duration": durationSeconds})
	} else {
		tx = tx.Update("task_duration", durationSeconds)
	}
	return tx.Error
}

func clickHouseLogOrder(prefix string) string {
	return prefix + "created_at desc, " + prefix + "request_id desc"
}

func assignDisplayLogIds(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].Id = startIdx + i + 1
	}
}

// userLogDroppedOtherKeys 是客户日志里必须删掉的 other 字段 —— 全是渠道/上游痕迹。
//
// 口径（2026-10-30 老板定）：**凡是能看出走了哪个渠道、哪个上游的，一律过滤掉**。
// 客户不需要知道我们内部怎么调度；知道了就能反推货源、比价、绕开我们直接对接。
// 管理员走 GetAllLogs，不经过这里，排障时仍能看到全部原文。
//
// ⚠️ 这份清单被 model/channel_hide_guard_test.go 逐项锁住，删任何一行都会红。
// 不同链路写的 key 不一样（channel / channel_id / channel_type 三种写法都出现过），
// 看着冗余，实际缺一不可。加新 key 的标准：它能不能帮客户定位到某个渠道或上游。
var userLogDroppedOtherKeys = []string{
	"channel_id",          // 渠道 ID：一看编号就能对上渠道
	"channel_name",        // 渠道名（"DashScope-Wan3" 这种直接点名货源）
	"channel_type",        // 渠道类型编号
	"channel",             // 部分链路写成 channel
	"upstream_request_id", // 上游任务号：能拿去上游后台查
	"upstream_model_name", // 上游模型名（"wan-3.0"）
	"is_model_mapped",     // 有没有做模型映射：本身就是改派/映射的痕迹
	"route_target_model",  // 条件路由改派的目标模型
	"admin_info",          // 管理员排障信息（含 use_channel 候选链）
	"audit_info",          // 操作审计（含 operator/route 信息）
}

// userLogRedactedOtherKeys 是客户日志里要**脱敏但保留**的 other 字段。
//
// 为什么不删：这些字段承载客户必须知道的信息。
// 真实库里退款日志的 other["reason"] 是
// "生成结果疑似包含真人面部，未通过内容安全审核，请更换或风格化相关素材后重试" ——
// 客户被扣了钱又被退款，得知道为什么；一刀切删掉等于让他对着一条空记录猜。
//
// 但里面的上游痕迹要洗掉（万一 reason 里带了渠道名/上游地址）。
var userLogRedactedOtherKeys = []string{
	"reason", // 退款/差额结算原因
}

func formatUserLogs(logs []*Log, startIdx int) {
	// ⚠️ 改这个函数或改 Log / userLogDroppedOtherKeys 之前，先看
	// model/channel_hide_guard_test.go —— 那里把每条清理规则都变成了断言。
	//
	// 日志有**两个**渠道出口，漏一个都算泄露：
	//   ① 结构体字段 ChannelId / ChannelName / UpstreamRequestId（下面三行清掉）
	//   ② Other 这个 JSON 字符串，里面塞着 channel_id / channel_name /
	//      upstream_model_name / admin_info …（靠 userLogDroppedOtherKeys 逐个删）
	//
	// ② 是最容易漏的：它是字符串，结构体层面看不出任何问题，加字段、改类型
	// 都不会报错，只有逐个 key 删才管用。给 Other 里加新 key 时，
	// 问一句「这个 key 能帮客户定位到具体渠道或上游吗」，能就加进删除清单。
	for i := range logs {
		// 渠道信息一律不给客户：ID 置 0、名字清空、上游任务号清空。
		// 前端日志页的渠道列本来就是 admin only，普通用户置 0 不影响展示。
		logs[i].ChannelId = 0
		logs[i].ChannelName = ""
		logs[i].UpstreamRequestId = ""
		var otherMap map[string]interface{}
		otherMap, _ = common.StrToMap(logs[i].Other)
		if otherMap != nil {
			for _, key := range userLogDroppedOtherKeys {
				delete(otherMap, key)
			}
			// delete(otherMap, "reject_reason")
			delete(otherMap, "stream_status")
			// 保留但脱敏：客户需要看懂发生了什么，只是不能看出货源。
			for _, key := range userLogRedactedOtherKeys {
				if raw, ok := otherMap[key].(string); ok && raw != "" {
					otherMap[key] = RedactUpstreamPlatformWords(RedactNetworkError(RedactUserLogFlash(RedactInternalRouteShell(RedactUpstreamText(raw, logs[i].ModelName)))))
				}
			}
		}
		// 正文脱敏：**所有日志类型**都要做，不只是错误日志。
		//
		// 为什么：退款日志（type=6）的正文是内部成本核算说明，
		// 里面写着"MegaAI 渠道 wan-3.0 30 秒 720p（上游 task_id=…）"——
		// 那是运营手写的结算备注，客户在日志页一眼就能看到真实货源。
		// 消费日志（type=2）同理（"操作 generate, 计算参数：seconds: 12.00"
		// 这种还好，但历史上有过带渠道名的备注）。
		//
		// 口径：地址一律摘、供应商词一律换成「上游」（所有模型）；
		// 上游模型名只在别名模型下替换 —— 非别名模型提到客户自己买的模型名是正常的。
	// ModelName 已经是用户请求的源模型（条件路由改派时见 taskLogModelName），
	// 所以这里的白名单判断天然按源模型口径走。
	//
	// 最后再走一次 RedactUserLogFlash：日志是事后可导出的记录，flash 这个档位名
	// 一律不留下（哪怕客户买的就是 flash 档），口径见该函数注释。即时接口文案
	// （respondTaskError / TaskModel2Dto）不受影响，仍按「客户自己买的名字不改」。
	//
	// 再走一次 RedactInternalRouteShell：摘掉「T3 线路」「改派线路」「原线路」
	// 这类内部改派线路代号（2026-12-08 老板口径）。生产实测 logs.id=37804 的
	// other.reason 就是 "T3 线路生成失败：…" —— 不摘就把内部调度代号给了客户。
	//
	// 最后再走一次 RedactNetworkError：摘掉 net::ERR_HTTP2_PROTOCOL_ERROR 这类
	// 网络层错误码（2026-12-08 老板口径）。生产实测 logs.id=36626 的 reason 是
	// "改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR" —— 光摘线路代号
	// 不够，剩下的错误码仍然暴露我们的传输层实现。
	//
	// 最外层再走 RedactUpstreamPlatformWords：删掉 "TikTok" 这类上游平台展示名
	//（2026-12-09 老板口径）。只删客户日志出口，数据库与管理员面（GetAllLogs）
	// 保留原文供排障。
	logs[i].Content = RedactUpstreamPlatformWords(RedactNetworkError(RedactInternalRouteShell(RedactUserLogFlash(RedactUpstreamText(logs[i].Content, logs[i].ModelName)))))
		logs[i].Other = common.MapToJsonStr(otherMap)
	}
	assignDisplayLogIds(logs, startIdx)
}

func GetLogByTokenId(tokenId int) (logs []*Log, err error) {
	order := "id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	err = LOG_DB.Model(&Log{}).Where("token_id = ?", tokenId).Order(order).Limit(common.MaxRecentItems).Find(&logs).Error
	formatUserLogs(logs, 0)
	return logs, err
}

func RecordLog(userId int, logType int, content string) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// RecordLogWithAdminInfo 记录操作日志，并将管理员相关信息存入 Other.admin_info，
func RecordLogWithAdminInfo(userId int, logType int, content string, adminInfo map[string]interface{}) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	if len(adminInfo) > 0 {
		other := map[string]interface{}{
			"admin_info": adminInfo,
		}
		log.Other = common.MapToJsonStr(other)
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// buildOpField 构建语言无关的操作描述（写入 Other.op）。
// 前端依据 action(稳定操作标识) + params(结构化参数) 在渲染期用 i18n 本地化展示，
// 因此不在数据库中存储自然语言句子。
func buildOpField(action string, params map[string]interface{}) map[string]interface{} {
	op := map[string]interface{}{
		"action": action,
	}
	if len(params) > 0 {
		op["params"] = params
	}
	return op
}

// RecordLoginLog 记录用户登录成功的审计日志（type=LogTypeLogin）。
// username 由调用方传入（登录流程已持有用户对象），避免额外的数据库查询。
// content 为英文兜底文本（用于导出/经典前端）；action+params 供前端本地化渲染。
// extra 可携带 login_method、user_agent 等附加信息（普通用户可见）。
func RecordLoginLog(userId int, username string, content string, ip string, action string, params map[string]interface{}, extra map[string]interface{}) {
	other := map[string]interface{}{}
	for k, v := range extra {
		other[k] = v
	}
	other["op"] = buildOpField(action, params)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeLogin,
		Content:   content,
		Ip:        ip,
		Other:     common.MapToJsonStr(other),
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record login log: " + err.Error())
	}
}

// RecordOperationAuditLog 记录管理/高危操作审计日志（type=LogTypeManage）。
// logUserId 为日志归属者，管理审计日志应归属实际操作者；目标资源/用户放入
// action params。username 内部按 logUserId 查询。content 为英文兜底文本（导出/经典前端用）。
// action+params 写入 Other.op，供前端本地化渲染（普通用户可见，不含敏感信息）。
// adminInfo 存放操作者身份（写入 Other.admin_info，普通用户查询时剥离）；
// auditInfo 存放路由/方法/结果等中间件兜底信息（写入 Other.audit_info，普通用户查询时剥离）。
func RecordOperationAuditLog(logUserId int, content string, ip string, action string, params map[string]interface{}, adminInfo map[string]interface{}, auditInfo map[string]interface{}) {
	username, _ := GetUsernameById(logUserId, false)
	other := map[string]interface{}{
		"op": buildOpField(action, params),
	}
	if len(adminInfo) > 0 {
		other["admin_info"] = adminInfo
	}
	if len(auditInfo) > 0 {
		other["audit_info"] = auditInfo
	}
	log := &Log{
		UserId:    logUserId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeManage,
		Content:   content,
		Ip:        ip,
		Other:     common.MapToJsonStr(other),
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record operation audit log: " + err.Error())
	}
}

func RecordTopupLog(userId int, content string, callerIp string, paymentMethod string, callbackPaymentMethod string) {
	username, _ := GetUsernameById(userId, false)
	adminInfo := map[string]interface{}{
		"server_ip":               common.GetIp(),
		"node_name":               common.NodeName,
		"caller_ip":               callerIp,
		"payment_method":          paymentMethod,
		"callback_payment_method": callbackPaymentMethod,
		"version":                 common.Version,
	}
	other := map[string]interface{}{
		"admin_info": adminInfo,
	}
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   content,
		Ip:        callerIp,
		Other:     common.MapToJsonStr(other),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record topup log: " + err.Error())
	}
}

func RecordErrorLog(c *gin.Context, userId int, channelId int, modelName string, tokenName string, content string, tokenId int, useTimeSeconds int,
	isStream bool, group string, other map[string]interface{}) {
	logger.LogInfo(c, fmt.Sprintf("record error log: userId=%d, channelId=%d, modelName=%s, tokenName=%s, content=%s", userId, channelId, modelName, tokenName, common.LocalLogPreview(content)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	otherStr := common.MapToJsonStr(other)
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        common.GetTimestamp(),
		Type:             LogTypeError,
		Content:          content,
		PromptTokens:     0,
		CompletionTokens: 0,
		TokenName:        tokenName,
		ModelName:        modelName,
		Quota:            0,
		ChannelId:        channelId,
		TokenId:          tokenId,
		UseTime:          useTimeSeconds,
		IsStream:         isStream,
		Group:            group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	}
}

type RecordConsumeLogParams struct {
	ChannelId        int                    `json:"channel_id"`
	PromptTokens     int                    `json:"prompt_tokens"`
	CompletionTokens int                    `json:"completion_tokens"`
	ModelName        string                 `json:"model_name"`
	TokenName        string                 `json:"token_name"`
	Quota            int                    `json:"quota"`
	Content          string                 `json:"content"`
	TokenId          int                    `json:"token_id"`
	UseTimeSeconds   int                    `json:"use_time_seconds"`
	IsStream         bool                   `json:"is_stream"`
	Group            string                 `json:"group"`
	// TaskId 是本站公开任务号（task_xxx）。任务类请求填它，
	// 任务跑完后靠它把真实完成时长回填到这条日志上（见 UpdateLogTaskDuration）。
	// 文本类请求留空。
	TaskId string                 `json:"task_id"`
	Other  map[string]interface{} `json:"other"`
}

func RecordConsumeLog(c *gin.Context, userId int, params RecordConsumeLogParams) {
	if !common.LogConsumeEnabled {
		return
	}
	logger.LogInfo(c, fmt.Sprintf("record consume log: userId=%d, params=%s", userId, common.GetJsonString(params)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	createdAt := common.GetTimestamp()
	otherStr := common.MapToJsonStr(params.Other)
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		Content:          params.Content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        params.ModelName,
		Quota:            params.Quota,
		ChannelId:        params.ChannelId,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		TaskId:            params.TaskId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	}
	if common.DataExportEnabled {
		LogQuotaData(QuotaDataLogParams{
			UserID:    userId,
			Username:  username,
			ModelName: params.ModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			TokenUsed: params.PromptTokens + params.CompletionTokens,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			ChannelID: params.ChannelId,
			NodeName:  common.NodeName,
		})
	}
}

type RecordTaskBillingLogParams struct {
	UserId    int
	LogType   int
	Content   string
	ChannelId int
	ModelName string
	Quota     int
	TokenId   int
	Group     string
	Other     map[string]interface{}
	NodeName  string // 任务发起节点；为空时回退当前节点
}

func RecordTaskBillingLog(params RecordTaskBillingLogParams) {
	if params.LogType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(params.UserId, false)
	tokenName := ""
	if params.TokenId > 0 {
		if token, err := GetTokenById(params.TokenId); err == nil {
			tokenName = token.Name
		}
	}
	createdAt := common.GetTimestamp()
	log := &Log{
		UserId:    params.UserId,
		Username:  username,
		CreatedAt: createdAt,
		Type:      params.LogType,
		Content:   params.Content,
		TokenName: tokenName,
		ModelName: params.ModelName,
		Quota:     params.Quota,
		ChannelId: params.ChannelId,
		TokenId:   params.TokenId,
		Group:     params.Group,
		Other:     common.MapToJsonStr(params.Other),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record task billing log: " + err.Error())
	}
	if params.LogType == LogTypeConsume && common.DataExportEnabled {
		nodeName := params.NodeName
		if nodeName == "" {
			nodeName = common.NodeName
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:    params.UserId,
			Username:  username,
			ModelName: params.ModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			ChannelID: params.ChannelId,
			NodeName:  nodeName,
		})
	}
}

func GetAllLogs(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, startIdx int, num int, channel int, group string, requestId string, upstreamRequestId string) (logs []*Log, total int64, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB
	} else {
		tx = LOG_DB.Where("logs.type = ?", logType)
	}

	if tx, err = applyLogModelNameFilter(tx, modelName); err != nil {
		return nil, 0, err
	}
	// 内部改派线路的记录不显示在管理员用量日志页（2026-12-08 老板口径）。
	//
	// 为什么不按模型名单独筛：这批模型名（T3/T5/kivo）本身就是客户请求的
	// 源模型名，生产上 189 条里 138 条是真实客户单（token 188 arcreel）。
	// 只在「令牌属于管理员账号」时才排除，真实客户账目一条不丢。
	//
	// 详见 model/log_internal_route_redact.go 的口径说明。
	if tx, err = applyInternalRouteLogFilter(tx, true); err != nil {
		return nil, 0, err
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.username", username); err != nil {
		return nil, 0, err
	}
	if tokenName = strings.TrimSpace(tokenName); tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId = strings.TrimSpace(requestId); requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if upstreamRequestId = strings.TrimSpace(upstreamRequestId); upstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", upstreamRequestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if channel != 0 {
		tx = tx.Where("logs.channel_id = ?", channel)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	err = tx.Model(&Log{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	order := "logs.created_at desc, logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assignDisplayLogIds(logs, startIdx)
	}

	channelIds := types.NewSet[int]()
	for _, log := range logs {
		if log.ChannelId != 0 {
			channelIds.Add(log.ChannelId)
		}
	}

	if channelIds.Len() > 0 {
		var channels []struct {
			Id   int    `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		if common.MemoryCacheEnabled {
			// Cache get channel
			for _, channelId := range channelIds.Items() {
				if cacheChannel, err := CacheGetChannel(channelId); err == nil {
					channels = append(channels, struct {
						Id   int    `gorm:"column:id"`
						Name string `gorm:"column:name"`
					}{
						Id:   channelId,
						Name: cacheChannel.Name,
					})
				}
			}
		} else {
			// Bulk query channels from DB
			if err = DB.Table("channels").Select("id, name").Where("id IN ?", channelIds.Items()).Find(&channels).Error; err != nil {
				return logs, total, err
			}
		}
		channelMap := make(map[int]string, len(channels))
		for _, channel := range channels {
			channelMap[channel.Id] = channel.Name
		}
		for i := range logs {
			logs[i].ChannelName = channelMap[logs[i].ChannelId]
		}
	}

	return logs, total, err
}

const logSearchCountLimit = 10000

// operatorCostLedgerTokenName 是运营内部成本台账的令牌名标记。
//
// 这类记录由运营手工写库（scripts/prod-log-*.sql），正文是内部核算明细，
// 含上游任务号、上游内部 ID、上游成本与渠道名 —— 客户侧一律不给。
const operatorCostLedgerTokenName = "OPERATOR-COST-ACCOUNTING"

// operatorCostLedgerContentPrefix 是运营内部成本台账的正文前缀标记。
//
// 有些台账是跟着退款日志（type=6）一起写的，token_name 是正常的（auto / 1），
// 只能靠正文前缀识别。
const operatorCostLedgerContentPrefix = "OPERATOR-COST-ACCOUNTING"

func GetUserLogs(userId int, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int, group string, requestId string, upstreamRequestId string) (logs []*Log, total int64, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB.Where("logs.user_id = ?", userId)
	} else {
		tx = LOG_DB.Where("logs.user_id = ? and logs.type = ?", userId, logType)
	}

	// 运营内部台账不给客户看。
	//
	// 为什么不能靠脱敏解决：这些记录是运营用 SQL 手写的成本核算台账，
	// 正文是自由文本（"OPERATOR-COST-ACCOUNTING 用户明确允许的真实任务测试：
	// MegaAI 渠道 wan-3.0 30 秒 720p（本站 task_xxx / 上游 task_id=xxx /
	// 上游内部 vid_xxx）…billing_amount=1.8 CNY…"），
	// 里面塞着上游任务号、上游内部 ID、上游成本与渠道名 ——
	// 词表遮不干净（上游 task_id 是 UUID，规则里没有对应模式）。
	//
	// 两种形态都要拦：
	//   · token_name = OPERATOR-COST-ACCOUNTING（运营用 SQL 写的台账）
	//   · 正文以 OPERATOR-COST-ACCOUNTING 开头（跟着退款日志一起写的备注）
	//
	// 为什么能直接滤掉：这是**运营自己的记账**，客户看到没有任何意义，
	// 客户侧的退款留痕（type=6 的退款日志）已经单独记着。
	//
	// 管理员走 GetAllLogs，不经过这里，排障时仍能看到全部原文。
	tx = tx.Where("logs.token_name <> ?", operatorCostLedgerTokenName)
	tx = tx.Where("logs.content NOT LIKE ?", operatorCostLedgerContentPrefix+"%")

	// 内部改派线路的记录同样不给客户看。
	//
	// 为什么这里也要加：管理员账号在客户日志页里也能看到自己的记录
	// （GetUserLogs 按 user_id 过滤，admin 的日志在自己的名下）。
	// 真实客户不受影响 —— 客户令牌不属于管理员账号。
	if tx, err = applyInternalRouteLogFilter(tx, true); err != nil {
		return nil, 0, err
	}

	if tx, err = applyLogModelNameFilter(tx, modelName); err != nil {
		return nil, 0, err
	}
	if tokenName = strings.TrimSpace(tokenName); tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId = strings.TrimSpace(requestId); requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if upstreamRequestId = strings.TrimSpace(upstreamRequestId); upstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", upstreamRequestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if group = strings.TrimSpace(group); group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	err = tx.Model(&Log{}).Limit(logSearchCountLimit).Count(&total).Error
	if err != nil {
		common.SysError("failed to count user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}
	order := "logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		common.SysError("failed to search user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}

	formatUserLogs(logs, startIdx)
	return logs, total, err
}

type Stat struct {
	Quota int `json:"quota"`
	Rpm   int `json:"rpm"`
	Tpm   int `json:"tpm"`
}

func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, channel int, group string) (stat Stat, err error) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(quota), 0) quota")

	// 为rpm和tpm创建单独的查询
	rpmTpmQuery := LOG_DB.Table("logs").Select("count(*) rpm, COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0) tpm")

	if tx, err = applyExplicitLogTextFilter(tx, "username", username); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "username", username); err != nil {
		return stat, err
	}
	if tokenName = strings.TrimSpace(tokenName); tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
		rpmTpmQuery = rpmTpmQuery.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if tx, err = applyLogModelNameFilter(tx, modelName); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyLogModelNameFilter(rpmTpmQuery, modelName); err != nil {
		return stat, err
	}
	// 内部改派线路的记录不计入统计 —— 与列表（GetAllLogs / GetUserLogs）
	// 同一口径。否则会出现「列表少了记录、统计金额却没变」的鬼故事。
	//
	// 这里用**裸列名**（不带表前缀）：SumUsedQuota 走 LOG_DB.Table("logs")，
	// 前缀写法在部分数据库上会报「表别名不存在」。
	if tx, err = applyInternalRouteLogFilter(tx, false); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyInternalRouteLogFilter(rpmTpmQuery, false); err != nil {
		return stat, err
	}
	if channel != 0 {
		tx = tx.Where("channel_id = ?", channel)
		rpmTpmQuery = rpmTpmQuery.Where("channel_id = ?", channel)
	}
	if group = strings.TrimSpace(group); group != "" {
		tx = tx.Where(logGroupCol+" = ?", group)
		rpmTpmQuery = rpmTpmQuery.Where(logGroupCol+" = ?", group)
	}

	tx = tx.Where("type = ?", LogTypeConsume)
	rpmTpmQuery = rpmTpmQuery.Where("type = ?", LogTypeConsume)

	// 只统计最近60秒的rpm和tpm
	rpmTpmQuery = rpmTpmQuery.Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix())

	// 执行查询
	if err := tx.Scan(&stat).Error; err != nil {
		common.SysError("failed to query log stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	if err := rpmTpmQuery.Scan(&stat).Error; err != nil {
		common.SysError("failed to query rpm/tpm stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}

	return stat, nil
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0)")
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

func CountOldLog(ctx context.Context, targetTimestamp int64) (int64, error) {
	var total int64
	if err := LOG_DB.WithContext(ctx).Model(&Log{}).Where("created_at < ?", targetTimestamp).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func DeleteOldLogBatch(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	if limit <= 0 {
		limit = 100
	}
	if nil != ctx.Err() {
		return 0, ctx.Err()
	}

	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse DELETE is a heavy mutation that rewrites data parts, so
		// per-batch mutations would be pathologically slow. Remove all matching
		// rows in a single synchronous mutation regardless of limit; the reported
		// count lets the caller's progress loop complete in one pass.
		total, err := CountOldLog(ctx, targetTimestamp)
		if err != nil {
			return 0, err
		}
		if total == 0 {
			return 0, nil
		}
		if err := LOG_DB.WithContext(ctx).Exec(
			"ALTER TABLE logs DELETE WHERE created_at < ? SETTINGS mutations_sync = 1",
			targetTimestamp,
		).Error; err != nil {
			return 0, err
		}
		return total, nil
	}

	result := LOG_DB.WithContext(ctx).Where("created_at < ?", targetTimestamp).Limit(limit).Delete(&Log{})
	if nil != result.Error {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

func DeleteOldLog(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	if limit <= 0 {
		limit = 100
	}

	var total int64 = 0

	for {
		if nil != ctx.Err() {
			return total, ctx.Err()
		}

		rowsAffected, err := DeleteOldLogBatch(ctx, targetTimestamp, limit)
		if nil != err {
			return total, err
		}

		total += rowsAffected

		if rowsAffected < int64(limit) {
			break
		}
	}

	return total, nil
}
