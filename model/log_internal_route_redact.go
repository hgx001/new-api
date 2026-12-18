package model

import (
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ════════════════════════════════════════════════════════════════════════════
// 内部改派线路痕迹的隐藏与脱敏
// ════════════════════════════════════════════════════════════════════════════
//
// 背景（2026-12-08 老板口径）：
// 站点内部有三条「手动改派线路」（T3 flash / T5 / kivo），Worker 侧给失败
// 任务加的文案外壳直接写着线路代号：
//
//	"T3 线路生成失败：提示词包含受限内容：…"
//	"改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR"
//	"原线路确认未受理，未产生上游任务，预扣已释放"
//
// 这些代号出现在**客户可见的日志与任务失败原因**里，就等于告诉客户
// 「你的单被改派到了哪条内部线路」。而线路代号反过来就是货源与调度策略，
// 客户拿到就能反推、比价、绕开我们直接对接 —— 与「凡是能看出走了哪个渠道
// 就一律过滤」是同一条口径（见 model/log.go 的 userLogDroppedOtherKeys）。
//
// 线上实测（logs 表，生产库）：
//
//	logs.id=37804  令牌「本地开发-local」(id=144)  渠道 #20 漫屋ArcReel
//	              模型 T3-seedance-2.5-flash  type=6 异步任务退款
//	              other.reason = "T3 线路生成失败：提示词包含受限内容：…"
//
// ────────────────────────────────────────────────────────────────────────────
// ⚠️ 为什么**不能**按模型名一刀切（本文件存在的根本原因）
//
// 站内模型名 T3-seedance-2.5-flash / T5-seedance-2.5 / seedance-2.5-kivo
// **是客户自己请求的源模型名**，不是内部改派痕迹：
//
//	生产实测：这四个模型名下的记录共 189 条，其中 138 条是 token 188
//	「arcreel」的**真实客户单**（route_origin_model 证明源模型就是它本身），
//	只有 23 条来自管理员账号自用的内部令牌。
//
// 按模型名过滤会把 138 条客户账目一起藏掉，客户对账会缺记录 —— 那比
// 「多露出一行文案」严重得多。所以这里只按**内部令牌 + 内部线路模型**的
// 组合来隐藏记录，绝不按模型名单独隐藏。
//
// ────────────────────────────────────────────────────────────────────────────
// 两条防线，各管各的
//
//	① 文案脱敏（对客可见的正文）  —— RedactInternalRouteShell
//	   把「T3 线路」「改派线路」「原线路」「班车」等内部代号换成中性表述。
//	   客户能看到「失败发生在调度环节」，但看不到代号与货源。
//
//	② 记录隐藏（管理员用量日志页） —— applyInternalRouteLogFilter
//	   把管理员账号自用令牌下的内部线路记录整条筛掉，避免截图外流时
//	   连模型名带渠道号一起外流。
//
// 管理员排障面（GetAllLogs 的原始数据、TaskModel2DtoForAdmin）保留原文，
// 需要深挖时仍能查库。

// internalRouteModels 是**内部改派线路**涉及的模型名集合。
//
// 口径：这三个名字正是站内三条手动改派线路的**源模型**
// （见 new-api 的 seedance25_kivo 与 t3t5_seedance25 两组路由，
// 以及 Worker 侧 shared/constants/rerouteTargets.ts 的 t5/t3flash/kivo）。
//
// ⚠️ 为什么这批模型名**仍然是客户自己买的商品**：客户直接请求
// 「T3-seedance-2.5-flash」时，源模型就是它自己（route_origin_model 为空），
// 日志与计费都必须照实显示 —— 那是客户自己的订单，不能因为名字碰巧
// 撞上内部线路就当成痕迹。所以「隐藏记录」必须同时满足两个条件。
//
// ⚠️ T1-seedance-2.5-720 **不在**这个集合里：它是独立上架的商品，
// 不参与任何改派路线。
var internalRouteModels = map[string]bool{
	"T3-seedance-2.5-flash": true,
	"T3-seedance-2.5":       true,
	"T5-seedance-2.5":       true,
	"seedance-2.5-kivo":     true,
}

// IsInternalRouteModel 判断模型名是不是内部改派线路涉及的模型。
func IsInternalRouteModel(modelName string) bool {
	return internalRouteModels[modelName]
}

// internalRouteShellPattern 匹配内部改派线路的**外壳名**。
//
// 覆盖全部已知形态：
//   - 班车            （2026-12-04 前的旧代号，历史日志里仍有）
//   - T5 线路 / T3 线路 / kivo 线路 / T3 flash 线路
//   - 改派线路
//   - 原线路
//
// ⚠️ 精度要求：**必须**要求线路代号后面紧跟失败外壳词，才认定为内部
// 线路叙述。
//
// 为什么不能见「kivo 线路」就摘：那是正常的中文句子也会写的组合
// （"这条 kivo 线路很快"）。无差别替换会把客户自己写的备注改成
// "这条 内部调度链路很快" —— 既丢了客户的原话，又显得系统在胡言乱语。
//
// ⚠️ 不能用前瞻 `(?=)`：Go 的 regexp 走 RE2，**不支持前瞻断言**
// （regexp.MustCompile 会直接 panic）。
//
// 也不能把失败外壳词写进各个交替分支里各自带一个捕获组 —— 那样
// 第一个分支匹配时 group 1 有值、第二个分支匹配时 group 1 是空的，
// 替换串里的 ${1} 会替换成空串（"T3 线路生成失败" → "内部调度链路"，
// 失败外壳词整个丢了）。
//
// 所以结构是：**所有外壳分支合成一个非捕获组**，后面只跟**一个**捕获组
// 收尾，捕获组永远是 group 1。
//
// 失败外壳词清单来自 Worker 侧实际产出的文案（cron_video_brach 的
// electron/remote/busRerouteRunner.ts 与 mediaProbeScripts.ts）：
//
//	`${label}提交失败：…`      `${label}生成失败：…`
//	`${label}产物物化失败：…`  `原线路确认未受理，…`
//
// ⚠️ 「产物物化失败」「确认」必须收进来：生产实测这两句都在真实日志里
// （logs.id=36626 / 37804 的 reason，以及 tasks 表的 fail_reason）。
var internalRouteShellPattern = regexp.MustCompile(
	`(?i)(?:(?:班车|T5|T3(?:\s*flash)?|kivo)\s*线路|改派\s*线路|原\s*线路)` +
		`(\s*(?:生成失败|提交失败|改派失败|任务失败|产物物化失败|失败|确认))`)

// internalRouteLegacyShellPattern 匹配**不带「线路」二字**的旧代号「班车」。
//
// 为什么单独一份：「班车」是 2026-12-04 之前的执行器代号，文案形态是
// 「班车生成失败：…」「班车提交失败：…」「班车产物物化失败：…」
// —— 后面直接跟失败外壳词，没有「线路」二字。
//
// 精度要求同样严格：必须紧跟失败外壳词。否则「班车到站了」这类
// 正常句子会被误伤（客户自己写的备注不能被改）。
//
// 「班车」这个词在普通中文里也常用（"班车到站"），所以判据必须是
// 「班车 + 失败外壳词」，不能只看「班车」二字。
var internalRouteLegacyShellPattern = regexp.MustCompile(
	`(?i)班车(\s*(?:生成失败|提交失败|改派失败|任务失败|产物物化失败|失败))`)

// internalRouteShellReplacementText 是摘掉线路代号后保留的中性表述。
//
// 为什么不是直接删空：那会让文案变成「生成失败：…」而丢掉"发生在调度环节"
// 这个信息。保留一个中性词，客户既不知道代号、也不知道货源，还知道
// 失败发生在内部调度这一层。
const internalRouteShellReplacementText = "内部调度链路"

// internalRouteShellReplacement 是实际使用的替换串。
//
// 末尾的 ${1} 是捕获组：把紧跟其后的失败外壳词原样带回来。
const internalRouteShellReplacement = internalRouteShellReplacementText + "${1}"

// internalRouteLegacyShellReplacement 是旧代号「班车」的替换串。
const internalRouteLegacyShellReplacement = internalRouteShellReplacementText + "${1}"

// internalRouteTailPattern 匹配文案里**孤立的线路模型名**（不带「线路」二字）。
//
// 场景：Worker 的线路名与模型名对齐后，失败文案有时直接写模型名本身，
// 例如 "T3-seedance-2.5-flash 生成失败：…"。这时壳名已经不是「T3 线路」，
// 只能靠模型名本身识别。
//
// ⚠️ 精度要求极高：这些串**同时也是客户自己请求的模型名**，客户在自己
// 日志里看到 model_name 列就是这个（那是有意保留的，用于对账）。所以这里
// 只处理「模型名后面紧跟失败外壳」这种**线路叙述**形态，而不是任何一次
// 模型名出现。
//
// 判据宁可漏（那只是文案没摘干净），也不能把客户自己的模型名从正文里
// 抹掉（那是更严重的错误）。
//
// 结构同 internalRouteShellPattern：所有分支合成一个非捕获组 + 末尾
// **唯一**捕获组收尾（Go RE2 不支持前瞻；多分支各带捕获组会让 ${1}
// 在部分分支里替换成空串）。
var internalRouteTailPattern = regexp.MustCompile(
	`(?i)(?:T3-seedance-2\.5-flash|T3-seedance-2\.5|T5-seedance-2\.5|seedance-2\.5-kivo)` +
		`(\s*(?:生成失败|提交失败|改派失败|任务失败|产物物化失败|失败))`)

// internalRouteTailReplacement 是孤立线路模型名被摘掉后的保留文案。
//
// 末尾的 ${1} 把失败外壳词原样带回来 —— 客户仍需知道「失败」这个事实。
const internalRouteTailReplacement = internalRouteShellReplacementText + "线路${1}"

// internalTierDisplayPattern 摘掉 Worker 失败文案里的「目标档位展示名」括号引用。
//
// 生产原文（2026-12-18 任务 5170）：
//
//	该模型档位（tiktok-视频模型-fast）只在「参考图转视频」下开放，必须加至少 1 张参考图…
//
// 括号里是路由目标档的内部展示名（tiktok-视频模型-fast / tiktok-seedance-2.0-fast），
// 不是客户请求的模型 —— 留在客户可见文案里等于把改派档位暴露给客户。
// 只摘这个括号，失败原因与动作（「只在参考图转视频下开放」「至少 1 张参考图」）原样保留。
var internalTierDisplayPattern = regexp.MustCompile(
	`（(?:tiktok-)?(?:视频模型-fast|seedance-2\.0-fast)）`)

// RedactInternalRouteShell 把文案里的**内部改派线路代号**换成中性表述。
//
// 出口范围（重要）：只用于**对客可见**的文案 ——
// 客户日志（formatUserLogs）与任务失败原因（relay.TaskModel2Dto 等）。
//
// 管理员排障面不走这里：管理员任务 DTO（TaskModel2DtoForAdmin）保留原文；
// 管理员**日志列表**（GetAllLogs）虽然不脱敏文案，但会整条排除
// 「内部令牌 + 内部线路模型」的记录（见 applyInternalRouteLogFilter）——
// 那不是文案脱敏，是记录级隐藏，管理员要深挖仍可查库。
//
// 为什么放在 model 包而不是 relay 包：日志出口（model/log.go）与任务出口
// （relay/relay_task.go）都要用，映射表是同一份。
func RedactInternalRouteShell(text string) string {
	if text == "" {
		return text
	}
	// 先处理带「线路」二字的壳名（含旧代号「班车」）。
	text = internalRouteShellPattern.ReplaceAllString(text, internalRouteShellReplacement)
	// 再处理旧代号「班车」（不带「线路」二字的历史文案）。
	text = internalRouteLegacyShellPattern.ReplaceAllString(text, internalRouteLegacyShellReplacement)
	// 再处理裸露的模型名 + 失败外壳。
	text = internalRouteTailPattern.ReplaceAllString(text, internalRouteTailReplacement)
	// 最后摘掉「目标档位展示名」的括号引用（tiktok-视频模型-fast 等）。
	text = internalTierDisplayPattern.ReplaceAllString(text, "")
	return text
}

// internalRouteTokenIDs 返回**管理员/内部账号自用令牌**的 id 集合。
//
// 为什么按「令牌归属账号角色」而不是按令牌名：令牌名可以由客户自由命名，
// 按名字匹配既会漏（新建的开发令牌还没进名单）又会误伤（客户自己起个
// 「T3 线路客户A」就被筛掉）。而「属于 root/admin 账号」是内部令牌
// 唯一稳定的判据：客户账号的 role 都是普通用户（见 common.RoleCommonUser）。
//
// 生产实测：全站只有 1 个 role>=10 的账号（admin / id=28），其名下令牌
// 全部是开发、联调、自测用途。
func internalRouteTokenIDs() ([]int, error) {
	var adminIds []int
	if err := DB.Model(&User{}).
		Where("role >= ?", common.RoleAdminUser).
		Pluck("id", &adminIds).Error; err != nil {
		return nil, err
	}
	if len(adminIds) == 0 {
		return nil, nil
	}
	var tokenIds []int
	if err := DB.Model(&Token{}).
		Where("user_id IN ?", adminIds).
		Pluck("id", &tokenIds).Error; err != nil {
		return nil, err
	}
	return tokenIds, nil
}

// applyInternalRouteLogFilter 在日志查询里排除「内部令牌 + 内部线路模型」
// 这类记录。
//
// 作用面：
//   - 管理员「用量日志」页（GetAllLogs）—— 截图外流时不会连模型名带渠道号
//     一起外流；
//   - 统计（SumUsedQuota）—— 与列表同口径，否则会出现「列表少了记录、
//     统计金额却没变」的鬼故事；
//   - 客户/个人日志页（GetUserLogs）—— 管理员自己的个人日志里同样不该
//     出现这些内部记录（真实客户不受影响：客户令牌不属于管理员账号）。
//
// ⚠️ 列名带表前缀：GetAllLogs / GetUserLogs 用 "logs.xxx"，
// SumUsedQuota 用 LOG_DB.Table("logs") 后按裸列名写，两处不通用。
// 这里用参数化方式分别构造，避免漏写前缀导致 SQL 报错。
func applyInternalRouteLogFilter(tx *gorm.DB, withTablePrefix bool) (*gorm.DB, error) {
	tokenIds, err := internalRouteTokenIDs()
	if err != nil || len(tokenIds) == 0 {
		// 取不到内部令牌名单时**不过滤**：宁可多显示，也绝不让日志页
		// 因为一次查询失败就整页报错或静默改变统计口径。
		return tx, nil
	}
	modelNames := make([]string, 0, len(internalRouteModels))
	for name := range internalRouteModels {
		modelNames = append(modelNames, name)
	}
	if withTablePrefix {
		return tx.Where(
			"NOT (logs.model_name IN ? AND logs.token_id IN ?)",
			modelNames, tokenIds), nil
	}
	return tx.Where(
		"NOT (model_name IN ? AND token_id IN ?)",
		modelNames, tokenIds), nil
}

// internalRouteLogFilterActive 报告内部线路记录过滤是否生效。
//
// 只给测试与排障用：过滤依赖 tokens/users 两张表，测试库若没有管理员
// 账号，过滤会静默不生效 —— 测试必须能区分「过滤生效但没命中」与
// 「过滤压根没跑」。
func internalRouteLogFilterActive() bool {
	tokenIds, err := internalRouteTokenIDs()
	return err == nil && len(tokenIds) > 0
}

// trimRouteModelName 去掉模型名两端空白（历史数据里存在带空格的模型名）。
func trimRouteModelName(name string) string {
	return strings.TrimSpace(name)
}
