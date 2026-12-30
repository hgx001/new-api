// Package seedanceroute_setting 保存「seedance2.5-特惠 → seedance-2-5」条件路由的配置。
//
// 为什么单独一个包：这份配置描述的是「什么条件下把请求改派到另一个模型」这件事本身，
// 不是通用的倍率表，也不是模型定价。放独立包里，路由中间件只依赖这一份策略，
// 不会把计费链（ratio_setting）和路由决策耦合在一起。
//
// 为什么需要它：同一个对外模型名，超时长改派目标是 seedance-2-5（按次 ¥3.50，
// 2026-11-12 起常驻视频生成车站/班车），
// 其余情况走有赞链路（按秒 ¥0.20/秒）。两条链路的成本结构完全不同，
// 必须由开关控制、且默认关闭 —— 没有这个 option 时行为与改造前完全一致。
//
// 数据流：
//
//	管理员/SQL 改 options 表的 Seedance25TeHuiRoute30s
//	  → model/option.go 分发到本包 UpdateFromJSONString
//	  → middleware/seedance_route.go 在 Distribute 之前读 Get()
//	  → 命中则改写请求体（model 换成目标模型 + 参考图转格式）
//	  → 后续选渠道/计费全部自动正确（不需要改任何 adaptor）
package seedanceroute_setting

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// OptionKey 是这份配置在 options 表里的键名。
const OptionKey = "Seedance25TeHuiRoute30s"

// MaintenanceKeyOption 是「条件路由运维开关」的共享密钥在 options 表里的键名。
//
// 为什么单独一个 option 而不是塞进 Policy：Policy 会被 Get() 返回、会被
// MarshalJSONString 序列化进 common.OptionMap，密钥混在里面很容易随日志或
// 调试输出泄露。单独一个键，只有鉴权中间件读它。
//
// 空值 = 运维接口关闭（返回 404），这是默认状态。
const MaintenanceKeyOption = "VideoRouteMaintenanceKey"

// Policy 是条件路由策略。
//
// 目前有**八条独立规则**，其中规则一~七共用 Enabled 总开关与 SourceModel：
//
//	规则八（全量兜底）：源模型收到的**所有**请求 → cp-seedance-2.5（最优先，
//	                   不依赖 Enabled，是「源链路彻底不可用」时的逃生口）
//	规则五（故障转移）：FailoverSourceModel 源链路不可用 → FailoverTargetModel（独立字段）
//	规则三（首尾帧）：SourceModel + media 含 first_frame/last_frame → FramesTargetModel
//	规则一（改派豆包）：SourceModel + 不带参考视频/音频 → TargetModel（豆包按次）
//	                   （2026-11-20 起不再看时长与比例，只看有没有参考音视频）
//	规则二（比例）：SourceModel + TriggerRatio 比例 → RatioTargetModel
//	               生产 2026-11-11 起：9:16 → wan3.0-720p-特惠-内链（心笔 480P 链路）
//
// 2026-11-11 删除原「规则四（长提示词 > 5000 字符 → TargetModel）」：
// 它几乎总被规则一抢先，且超长提示词已有 Wan3PromptCompress 处理，
// 不需要第二条隐式改派。中间件里不再读提示词长度，Policy 也不再有对应字段。
//
// **优先级：规则五 → 规则三 → 规则一 → 规则二。**
//
//	规则一/二之间：老板 2026-10-30 拍板「长时长优先」，即超过阈值的 9:16 走豆包，
//	  只有未超阈值的 9:16 才走比例规则。
//
//	规则三为什么必须排在最前：源链路（youzan wan3）**已经彻底不收首尾帧**
//	  （2026-10-28 上游取消 firstFrameAssetId/lastFrameAssetId），带首尾帧的请求
//	  打到源模型必然 400；而规则一的目标（漫屋）**也不支持首尾帧**。
//	  所以「带首尾帧」的请求只有 wan3 直连能跑，这个约束优先级高于时长/比例
//	  的成本优化 —— 否则 30 秒的首尾帧请求会被规则一改派到漫屋，直接失败。
//
// ⚠️ 规则二/三/五的字段**全部 omitempty 且可为空**：旧的生产 option JSON 里没有它们，
// 解析后为空 → 对应规则不生效 → 行为与改造前逐字节一致。这是硬要求，
// 因为改这份配置的人不一定同步改 SQL。
type Policy struct {
	// Enabled 总开关。false = 完全不路由，全部走源模型（默认，行为不变）。
	Enabled bool `json:"enabled"`
	// SourceModel 源模型名（对外名，客户请求里写的那个）。三条规则共用。
	//
	// ⚠️ 保留这个字段是为了**向后兼容**：生产 options 里存的是单值格式
	// （"source_model": "seedance2.5-特惠"），它必须继续生效。
	//
	// 多源场景用 SourceModels；两个字段都配时取**并集**（不是覆盖）。
	SourceModel string `json:"source_model"`
	// SourceModels 是源模型的**列表**（2026-11-02 起）。
	//
	// 为什么需要：seedance2.5 促销族有两个对外模型名（母本 seedance2.5-特惠、
	// 活动版 seedance2.5-活动），它们是同一个商品的两档售价，必须**共享同一套
	// 路由规则** —— 尤其 30 秒规则：活动版走有赞成本 ¥4.50、卖 ¥4.50（零毛利），
	// 路由到豆包后成本 ≈ ¥0。
	//
	// 只有一个源模型时配置这个字段与配 SourceModel 完全等价。
	SourceModels []string `json:"source_models,omitempty"`
	// TargetModel 目标模型名（对外名），规则一用。
	TargetModel string `json:"target_model"`
	// TriggerSeconds 历史阈值（秒），2026-11-20 起**规则一不再读取**。
	//
	// 规则一口径改成「带不带参考音视频」后，时长不再是门槛。这个字段留在
	// 结构里有两个不能删的理由：
	//   · 生产 options 里存着 20，删字段会让旧策略 JSON 解析失败；
	//   · secondsRuleConfiguredFor 仍用 `TriggerSeconds > 0` 判「规则一配全了
	//     没有」。⚠️ 把它改成 0 会让规则一被判成未配全而**静默停机**（
	//     没有任何报错），所以不要以为它没用了就去清零。
	TriggerSeconds int `json:"trigger_seconds"`

	// SecondsRuleRatioGate 规则一的历史比例闸门（如 "9:16"）。
	//
	// **2026-11-20 起已失效**：规则一不再看比例，只按「带不带参考音视频」判定。
	// 字段留着是因为生产 options 里存过值，删字段会让旧策略 JSON 解析失败；
	// 判定函数（原 middleware.secondsRatioGatePasses）已随这次改口径删除，
	// 后台的 /policy/ratio-gate 写入口也只写不读。
	//
	// 与 TriggerRatio（规则二的触发比例）始终是**两个字段**：规则二在生产是关的，
	// 但两条规则的语义独立 —— 共用一个字段会让「开规则二」顺带改掉规则一的
	// 改派范围，属于隐式耦合。
	SecondsRuleRatioGate string `json:"seconds_rule_ratio_gate,omitempty"`

	// RatioTargetModel 规则二的目标模型名。空 = 规则二不启用。
	RatioTargetModel string `json:"ratio_target_model,omitempty"`
	// TriggerRatio 规则二的触发比例（如 "9:16"）。空 = 规则二不启用。
	TriggerRatio string `json:"trigger_ratio,omitempty"`

	// FramesTargetModel 规则三的目标模型名。空 = 规则三不启用。
	//
	// 触发条件没有可配的值：**请求 media 里出现 first_frame / last_frame 就命中**。
	// 首尾帧是能力约束不是调度偏好，不存在「阈值」可调。
	FramesTargetModel string `json:"frames_target_model,omitempty"`

	// ─────────────────── 规则六：短时长分流（short）───────────────────
	//
	// 源模型 + 请求时长 **≤ 阈值**（默认 10 秒）→ 改派到短时长目标。
	// 两个目标、两个开关（2026-11-13 心笔内链 → 2026-11-14 加有赞标准版兜底）：
	//
	//	1. 心笔内链（short_target_model + short_link_enabled，优先）：
	//	   wan3.0-720p-特惠-内链，480P 生成 + 超分 720P 交付，上游成本最低；
	//	2. 有赞标准版（short_youzan_enabled，兜底）：
	//	   wan3.0-video，与源链路同渠道同 adaptor，绕开 prime 的
	//	   PRIME_DURATION_TOO_SHORT（<10 秒不受理）。
	//
	// 优先级：心笔 > 有赞；两个开关都关闭 → 不路由，短请求走原链路。
	//
	// 与规则一**方向相反**：规则一是「太长 → 换到按次链路」，规则六是
	// 「太短 → 换到内链/标准档」。两者时长区间不重叠（≤阈值 与 >20），
	// 判定顺序不影响结果；但规则六必须排在规则二（比例）**之前** ——
	// 老板口径是「短任务优先」，9:16 的短任务也走分流目标。
	//
	// ShortTargetModel 是规则六（心笔路径）的目标模型名。空 = 心笔路径不启用。
	//
	// ⚠️ 与 TargetModel 一样 omitempty：旧的生产 option JSON 里没有它，
	// 解析后为空 → 心笔路径不生效 → 行为与改造前逐字节一致。
	ShortTargetModel string `json:"short_target_model,omitempty"`

	// ShortTriggerSeconds 是规则六的时长阈值（秒），**≤ 该值命中**。
	//
	// 0（或没配）= 用 DefaultShortTriggerSeconds（10 秒）。
	//
	// 为什么缺省不设成「不启用」：只配目标模型就开始分流，符合「加个条件，
	// 小于等于 10 秒走标准版」的原始诉求；要求必须同时配阈值，会让
	// 「配了目标却没生效」变成一个没有任何报错的静默故障。
	ShortTriggerSeconds int `json:"short_trigger_seconds,omitempty"`

	// ShortLinkEnabled 是规则六（短时长分流）的**全局链路开关**（2026-11-13 起）。
	//
	// 语义与豆包链路开关对齐（一个开关 = 心笔内链通不通）：
	//   - 开启：规则六按配置改派（≤阈值 → short_target_model）；
	//   - 关闭：规则六对所有源模型停用，短请求走原链路（不放行到目标）。
	//
	// 为什么用三态指针而不是 bool：**必须区分「没配」与「显式关闭」**。
	// 生产 option JSON 里没有这个字段，解析后是 nil —— 若按 bool 零值 false
	// 处理，升级当天就会静默停掉线上正在跑的分流，而且没有任何报错。
	// 所以：nil（没写这个字段）= 默认开启；显式 false = 关闭；显式 true = 明确开启。
	//
	// 与 source_overrides[模型].short_rule_enabled 的关系：那是**按源模型**的
	// 细粒度开关（只停一个成员），这个是**全局**闸门（一键全停）。
	// 两层任何一层关掉，规则六都不生效。
	ShortLinkEnabled *bool `json:"short_link_enabled,omitempty"`

	// ShortYouzanEnabled 是规则六「有赞标准版兜底」开关（2026-11-14 起）。
	//
	// 语义：心笔内链（short_link_enabled）优先；心笔关闭、无可用渠道或契约
	// 不兼容时，≤阈值的请求改派有赞标准版 wan3.0-video（同一 adaptor，
	// 入参契约与源链路一致，只换 model 并钉住源链路实际执行的分辨率档）。
	//
	// 两个开关都关闭 → 不路由，短请求走原链路（seedance2.5-特惠 → prime）。
	//
	// ⚠️ 用 bool 而不是三态指针：这是**新行为**，旧的生产 option JSON 里没有
	// 这个字段，解析后是零值 false = 不兜底，语义正好是「没配过就不生效」，
	// 升级当天线上流量逐字节不变（与 FailoverEnabled 同一口径）。
	ShortYouzanEnabled bool `json:"short_youzan_enabled,omitempty"`

	// ShortCapcutEnabled 是规则六第三分支「CapCut 满血档」的开关（2026-11-14 起）。
	//
	// 目标模型固定为 DefaultShortCapcutTargetModel（cp-seedance-2.0）——
	// 与另外两条分支一样是可配置的运营决策，但**互斥**：三条短时长分支同时
	// 只能有一条生效（写入口在 controller 侧保证，见 short_capcut.go）。
	//
	// ⚠️ 用 bool 而不是三态指针：这是**新行为**，旧的生产 option JSON 里没有
	// 这个字段，解析后是零值 false = 不启用，语义正好是「没配过就不生效」，
	// 升级当天线上流量逐字节不变（与 ShortYouzanEnabled 同一口径）。
	ShortCapcutEnabled bool `json:"short_capcut_enabled,omitempty"`

	// ShortFastEnabled 是规则六第四分支「豆包 Fast」的开关（2026-11-18 起）。
	//
	// 背景：促销族常驻上游换成 SJ-wan3-prime（**仅 15–30 秒、仅 720P**），
	// 5–14 秒的短请求必须改派到 seedance-2-0-fast（豆包官网，4–30 秒、
	// 480P/720P/1080P）执行，否则落到有赞会被上游拒。
	//
	// 触发口径（按源模型配置的阈值 still 生效）：
	//   - 720P/未指定：≤ short_trigger_seconds（生产配 14）命中；
	//   - 480P / 1080P：**任意时长**都命中 —— SJ 只支持 720P，
	//     非 720P 档位留在有赞必被拒（resolution_disabled）。
	//
	// 与另外三条短时长分支**互斥**（心笔 > 有赞标准版 > 豆包 Fast > CapCut），
	// 写入口在 controller 侧保证，读侧再按优先级兜底。
	//
	// ⚠️ 用 bool 而不是三态指针：这是**新行为**，旧的生产 option JSON 里没有
	// 这个字段，解析后是零值 false = 不启用，语义正好是「没配过就不生效」，
	// 升级当天线上流量逐字节不变（与 ShortYouzanEnabled / ShortCapcutEnabled 同一口径）。
	ShortFastEnabled bool `json:"short_fast_enabled,omitempty"`

	// ─────────────────── 规则十：seedance-2-5 短时长 → 豆包 Fast ───────────────────
	//
	// 触发：源模型 = seedance-2-5，请求时长 ≤ DoubaoFastShortTriggerSeconds（默认 15 秒，含）。
	// 目标：seedance-2-0-fast（同渠道 ch20、同 kindDoubaoVideo，只换模型名）。
	//
	// 与规则六的区别：规则六的源是促销族（source_models），规则十的源是
	// 规则一的**目标** seedance-2-5。后者绝不能塞进 source_models ——
	// 会连带激活规则一/二/三/七/八，形成改派到自己与全量兜底的连锁反应。
	//
	// 计费：客户买的是 seedance-2-5 的一口价（¥3.50/次），改派后仍按它收；
	// 中间件会打 ContextKeyRouteSuppressTaskRatios 屏蔽目标 adaptor 的按秒倍率。
	//
	// ⚠️ 用 bool 而不是三态指针：全新规则，旧生产 JSON 没有这个字段，
	// 解析为零值 false = 不启用，升级当天线上流量逐字节不变。
	DoubaoFastShortEnabled bool `json:"doubao_fast_short_enabled,omitempty"`

	// DoubaoFastShortTriggerSeconds 是规则十的时长上界（秒，含）。
	//
	// 0（或没配）= DefaultDoubaoFastTriggerSeconds（15 秒）。
	DoubaoFastShortTriggerSeconds int `json:"doubao_fast_short_trigger_seconds,omitempty"`

	// DoubaoFastShortTargetModel 是规则十的目标模型名。空 = 默认 seedance-2-0-fast。
	DoubaoFastShortTargetModel string `json:"doubao_fast_short_target_model,omitempty"`

	// ────────────── 规则七：电商内容 → 有赞优先（接不住才 CapCut）──────────────
	//
	// 触发源与前六条都不同：前六条看的是**请求的客观参数**（时长/比例/首尾帧），
	// 这条看的是**提示词的内容**（电商类 / 产品推荐）。
	//
	// 命中条件 = 内容命中（关键词）**或** 参数命中（勾选的 9:16 / 时长条件）。
	// 详见 ecom_route.go 的包头注释（为什么是「或」而不是「且」）。
	//
	// EcommerceEnabled 是规则七的总开关。false = 不生效（默认）。
	//
	// ⚠️ 用 bool 而不是三态指针：这是**全新**的规则，旧的生产 option JSON 里
	// 根本没有这个字段，解析后是零值 false = 不启用，语义正好是「没配过就不生效」，
	// 升级当天线上流量逐字节不变（与 FailoverEnabled / ShortYouzanEnabled 同一口径）。
	EcommerceEnabled bool `json:"ecommerce_enabled,omitempty"`

	// EcommerceTargetModel 是规则七的目标模型名。空 = 用 DefaultEcommerceTargetModel
	//（cp-seedance-2.5）。
	//
	// 同样支持按源模型覆盖（source_overrides[模型].ecommerce_target_model）。
	EcommerceTargetModel string `json:"ecommerce_target_model,omitempty"`

	// EcommercePromptKeywords 是电商/产品推荐的关键词表。空 = 用 DefaultEcommerceKeywords。
	//
	// 为什么不是唯一事实源：品类词每个运营不一样，关键词表天然需要按站点调；
	// 代码里那份默认值只保证「打开开关就有能用的起点」。
	EcommercePromptKeywords []string `json:"ecommerce_prompt_keywords,omitempty"`

	// EcommerceRatioCondition 是「9:16 比例」入口的勾选状态。
	//
	// 勾上 = 9:16 的请求也走规则七（不管提示词是不是电商类）。
	//
	// ⚠️ 与 TriggerRatio（规则二的触发比例）**分开存**：两条规则的语义独立 ——
	// 共用一个字段会让「开规则七」顺带改掉规则二的改派范围，属于隐式耦合。
	EcommerceRatioCondition bool `json:"ecommerce_ratio_condition,omitempty"`

	// EcommerceSecondsCondition 是「时长超过阈值」入口的勾选状态。
	EcommerceSecondsCondition bool `json:"ecommerce_seconds_condition,omitempty"`

	// EcommerceTriggerSecondsValue 是「时长条件」的阈值（秒），**超过**该值命中。
	// 0 = 用 DefaultEcommerceTriggerSeconds（20 秒）。
	EcommerceTriggerSecondsValue int `json:"ecommerce_trigger_seconds,omitempty"`

	// ─────────────────── 规则五：故障转移（failover）───────────────────
	//
	// 前三条规则的触发源都是**请求特征**（时长 / 比例 / 首尾帧），
	// 规则五的触发源完全不同：**源链路本身不可用**（额度用完 / 渠道被关）。
	//
	// 为什么必须独立成一条规则、不能塞进前三条：
	//  1. 触发条件不是「请求长什么样」，而是「渠道状态如何」，两者没有共同表达；
	//  2. 源模型的口径相反 —— 前三条是「促销族模型 → 别的模型」，
	//     规则五是「**已经是别的模型的对外名** → 备胎模型」；
	//     seedance-2-5 既是规则一的**目标**，又是规则五的**源**，
	//     混用同一份 source_models 会让「源 == 目标」的自循环风险出现；
	//  3. 规则五的可用性判定要查**渠道状态**，前三条不查。
	//
	// FailoverSourceModel 是「会触发故障转移的源模型名」（如 seedance-2-5）。
	//
	// ⚠️ **刻意与 SourceModel / SourceModels 分开存**：那两份是前三条规则的源，
	// 规则一的 target_model 恰好就是 seedance-2-5 —— 若把规则五的源写进
	// source_models，中间件会先命中规则一、又把请求改派成同一个模型名，
	// 形成「改派到自己」的循环。这里用独立字段，从结构上杜绝。
	FailoverSourceModel string `json:"failover_source_model,omitempty"`

	// FailoverTargetModel 是故障转移的目标模型名（备胎，如 wan3.0-班车）。空 = 规则五不启用。
	FailoverTargetModel string `json:"failover_target_model,omitempty"`

	// FailoverAltEnabled 是规则五「备选备胎」开关（2026-11-14 起）。
	//
	// 语义：豆包链路（seedance-2-5）不可用或被关闭时，
	//   - 打开：改派 cp-seedance-2.5flash（CapCut 2.5 Flash），
	//     按 480p 生成、交付前超分到 720P（与心笔内链同一套腾讯 MPS 超分）；
	//   - 关闭（默认）：仍走 failover_target_model（wan3.0-班车）。
	//
	// 为什么要第三个出口：班车是「同上游的车站队列」，排队时长不可控；
	// CapCut 是另一家上游（我们自己的账号池），豆包挂掉时它是**独立**的一条路。
	// 但它的契约更窄（只卖 480p/720p、无「自动」比例），所以默认不启用 ——
	// 运营确认成本与能力都能接受时再打开。
	//
	// ⚠️ 用 bool 而不是三态指针：这是**新增的备选出口**，旧的生产 option JSON 里
	// 没有这个字段，解析后是零值 false = 走班车，语义正好是「没配过就保持现状」，
	// 升级当天线上流量逐字节不变（与 FailoverEnabled / ShortYouzanEnabled 同一口径）。
	FailoverAltEnabled bool `json:"failover_alt_enabled,omitempty"`

	// FailoverAltModel 是备选备胎的模型名。空 = 用 DefaultFailoverAltModel。
	//
	// ⚠️ 只有 CapCut 2.5 Flash 这一个目标被代码支持：它的改写契约
	// （480p 生成 + 超分 720P、CapCut 比例表、单值参考视频槽）与其他模型都不同。
	// 配成别的名字时规则五**不生效**（回落班车），不做「按有赞契约改写」这种猜测 ——
	// 猜错的后果是「把能跑的请求改成跑不了的」。
	FailoverAltModel string `json:"failover_alt_model,omitempty"`

	// DoubaoLinkOffUntil 是豆包链路开关的关闭截止时间（Unix 秒）。
	// >0 且未到点 = 运营手动关闭了豆包链路（一个开关表达「豆包通不通」）：
	// 规则一对所有源模型停用（特惠/活动留在常驻链路）、故障转移强制判定源
	// 链路不可用（seedance-2-5 全部改派班车）。截止时间取下一个北京时间
	// 凌晨 2 点（豆包额度重置点），到点自动恢复为开启。0 = 开关开启。
	//
	// ⚠️ 这个字段只表达**人工关闭**。「接单数达上限」是另一种关闭
	// （没有自动恢复时间），由 DoubaoLinkMaxTasks + DoubaoLinkAcceptedTasks
	// 推导，不要复用这个字段表达 —— 复用会让「接满 3 单」在凌晨 2 点
	// 自动恢复，把没给的额度又发出去。
	DoubaoLinkOffUntil int64 `json:"doubao_link_off_until,omitempty"`

	// DoubaoLinkMaxTasks 是「豆包链路最多接多少单」。0 = 不限。
	//
	// 语义（2026-11-13 老板定）：豆包链路上游给的是运营自己掌握的一小批额度，
	// 运营要能说「这批只接 3 单，接满就关掉，我手动再打开时又来 3 单」。
	//
	// ⚠️ 0 = 不限是硬要求：旧的生产 option JSON 里没有这个字段，解析后是 0，
	// 行为必须与改造前逐字节一致 —— 不能因为加了字段就静默改变线上接单。
	DoubaoLinkMaxTasks int `json:"doubao_link_max_tasks,omitempty"`

	// DoubaoLinkAcceptedTasks 是「本轮已受理多少单」。手动重新打开时归零。
	//
	// 计数口径是**受理成功**的单数：必须打在「上游已受理」之后，
	// 打在请求进来时会把校验失败、渠道不可用、被上游拒绝的请求也算进去，
	// 额度会白扣。
	//
	// ⚠️ 「是否接满」是**算出来的**（本字段 >= DoubaoLinkMaxTasks），
	// 不额外存标记 —— 存了就多一个可能与计数不一致的真相源。
	DoubaoLinkAcceptedTasks int `json:"doubao_link_accepted_tasks,omitempty"`

	// ─────────────────── 规则八：全量兜底（total fallback）───────────────────
	//
	// TotalFallbackEnabled 是规则八的开关（2026-11-15 起）。
	//
	// 打开：seedance2.5-特惠 / seedance2.5-活动 收到的**所有**请求
	// 无条件改派 cp-seedance-2.5（不看时长/比例/内容/首尾帧）；
	// 关闭（默认）：规则八不参与调度，行为与改造前逐字节一致。
	//
	// 目的是「有赞链路彻底不可用」时的逃生口 —— 前七条规则都建立在
	// 「源链路至少能跑一部分」这个前提上，这条是唯一不依赖该前提的规则。
	//
	// ⚠️ 用 bool 而不是三态指针：这是**全新**的规则，旧的生产 option JSON 里
	// 根本没有这个字段，解析后是零值 false = 不启用，语义正好是「没配过就不生效」，
	// 升级当天线上流量逐字节不变（与 FailoverEnabled / ShortYouzanEnabled 同口径）。
	//
	// ⚠️ 与其它规则不同，它**不依赖 Enabled**（规则总开关）—— 理由见
	// total_fallback.go 包头注释：应急救援开关不能被「规则全停」连坐。
	TotalFallbackEnabled bool `json:"total_fallback_enabled,omitempty"`

	// ─────────────────── 规则九：音视频参考改派（ref AV）───────────────────
	//
	// RefAVCapcutEnabled 是规则九的开关（2026-11-16 起）。
	//
	// 打开：带参考视频/音频的请求（youzanwan3 adaptor 对 prime 外的所有模型
	// 都会 400 拒单）改派 cp-seedance-2.5，不再拒单；
	// 关闭：恢复拒单行为（请求留在源链路吃 400）。
	//
	// ⚠️ 用三态指针且 **nil = 默认开启**：与其它规则的「默认不生效」相反。
	// 其它规则是成本优化（不改派也能跑，只是贵），默认关闭符合「升级当天
	// 行为不变」；规则九是能力补位 —— 不改派就是拒单退款，不存在「留在
	// 源链路」这个可用选项，默认关闭等于把已修好的洞继续敞着。
	//
	// ⚠️ 与规则八相同，它**不依赖 Enabled**（规则总开关）：IsAnyRouteEnabled
	// 早退在中间件最前面，若依赖 Enabled，运营关总开关时会顺带复活拒单问题。
	// 详见 ref_av_route.go 包头注释。
	RefAVCapcutEnabled *bool `json:"ref_av_capcut_enabled,omitempty"`

	// FailoverEnabled 规则五的总开关。默认 false（不改派）。
	//
	// 用三态指针还是 bool：这里用 bool 即可，理由与 SecondsRuleEnabled 不同 ——
	// 规则五是**全新**的规则，旧的生产 option JSON 里根本没有这两个字段，
	// 解析后是零值 false = 不启用，语义正好是「没配过就不生效」。
	// 没有「升级当天静默改变行为」的风险。
	FailoverEnabled bool `json:"failover_enabled,omitempty"`

	// FailoverUnavailableUntil 是「源链路被判定为不可用」的截止时间（Unix 秒）。
	// 0 = 当前没有被判定为不可用。
	//
	// 为什么需要它：额度用完是**持续状态**，不是一次性的失败。渠道被 AutoBan
	// 下线时，渠道状态本身就是持久事实；但「额度用完但渠道没被下线」这种
	// 情况（上游只在任务终态回一句「今日额度已用完」）只能靠探针感知 ——
	// 而探针是**事件驱动**的，只在任务失败的那一刻才跑一次。
	// 没有这个时间戳，下一个请求进来时中间件根本不知道源链路已经坏了，
	// 会照常把请求送过去再失败一次（客户白等一轮 + 白烧一次预扣）。
	//
	// 判定不可用的时间点决定生效区间：探针在 T 时刻发现额度用完，
	// 就置成「T 起不可用」，直到 T+窗口期结束才恢复尝试。
	FailoverUnavailableUntil int64 `json:"failover_unavailable_until,omitempty"`

	// FailoverUnavailableReason 是「源链路不可用」的原因文案，给前端展示。
	FailoverUnavailableReason string `json:"failover_unavailable_reason,omitempty"`

	// FailoverUnavailableSource 是「谁判定源链路不可用」："auto"（额度探针）
	// 或 "manual"（管理员在后台标记）。空 = 未标记。
	//
	// 为什么必须区分：自动标记会在源链路成功出片后**自动解除**，
	// 人工标记不会（人工可能知道上游今天一直挂着）。前端如果只显示
	// 「不可用」，运营会以为关掉开关就等于源链路恢复了 —— 那是两种
	// 完全不同的语义（自动标记的开关是「要不要启用故障转移」，
	// 与「源链路好不好使」是两回事）。
	FailoverUnavailableSource string `json:"failover_unavailable_source,omitempty"`

	// SecondsRulePausedUntil 规则一的暂停截止时间（Unix 秒）。0 = 未暂停。
	//
	// 为什么需要「到期时间」而不是一个布尔开关：目标链路（豆包官网）的额度是
	// **按天**计的，用完当天不可用、到**北京时间凌晨 2 点**自动恢复（上游的真实
	// 重置点，不是午夜）。用布尔开关就得有人记得回来打开 —— 漏一次就会长期
	// 悄悄跑在另一条链路上，且没有任何报错。
	// 用到期时间，到点自动恢复，不需要任何人值守。
	//
	// ⚠️ **只影响规则一**。不要用 Enabled 来表达「暂停」：
	// Enabled 是两条规则的总开关，关掉会把「9:16 → wan3」也一起停掉。
	SecondsRulePausedUntil int64 `json:"seconds_rule_paused_until,omitempty"`

	// PauseSource 记录当前这次暂停是谁发起的："manual"（管理员）或
	// "auto"（额度探针）。空 = 未暂停。
	//
	// 为什么要区分：自动暂停不许覆盖人工暂停（人工可能停到月底、理由与
	// 额度无关），自动恢复也不许解除人工暂停。没有这个字段就分不清
	// 「谁停的」，两条规则只能靠猜。
	PauseSource string `json:"pause_source,omitempty"`

	// PauseReason 是自动暂停的原因文案，给前端直接展示（人工暂停时为空）。
	PauseReason string `json:"pause_reason,omitempty"`

	// SourceOverrides 是**按源模型分别配置**的目标模型覆盖（2026-11-03 起）。
	//
	// 为什么需要：source_models 是一个列表，三条规则**共用同一套目标模型**。
	// 但促销族的两个成员需要不同的兜底链路：
	//
	//	seedance2.5-特惠（母本，按秒 ¥0.20/秒）→ 30 秒走豆包 seedance-2-5（成本 ≈ ¥0）
	//	seedance2.5-活动（按次 ¥4.5/次）       → 30 秒走心笔 wan3.0-720p-按次
	//
	// 两者**不能共用目标模型**：母本按秒计价，活动版按次计价，
	// 目标链路的计费口径与能力都不同（心笔是固定 30 秒按次，
	// 豆包是按次且时长原样透传）。
	//
	// 只改 option 做不到这一点 —— 改了必然同时改到另一个成员。
	// 所以这里加一层「按源模型覆盖」：未覆盖的源模型继续用公共字段，
	// 行为与改造前逐字节一致。
	SourceOverrides map[string]SourceOverride `json:"source_overrides,omitempty"`

	// Wan3GuanwangTJEnabled 是「万相官网 → 客美 tj」改派开关（2026-11-19 起）。
	//
	// 打开：客户请求 wan3.0-video-官网 时，内部改名为 wan3.0-video-tj
	// （渠道 32 客美 Kemeitv），计费仍按客户请求的官网模型算；
	// 关闭（默认）：请求留在官网渠道，行为与改造前逐字节一致。
	//
	// 与上面那批规则**不是同一族**：那批是促销族（seedance2.5）的成本调度，
	// 本开关是万相官网与客美两条同源链路的**手动换货**开关。所以它独立于
	// Enabled（规则总开关）—— 打开总开关不该顺手把万相流量换渠道，
	// 关掉总开关也不该让这个按钮失灵（与 TotalFallbackEnabled / RefAVCapcutEnabled
	// 同一口径：用途完全不同的开关不能互相连坐）。
	//
	// 用 bool 而不是三态指针：这是**全新**开关，旧的生产 option JSON 里没有
	// 这个字段，解析后零值 false = 不改派，升级当天线上流量逐字节不变。
	Wan3GuanwangTJEnabled bool `json:"wan3_guanwang_tj_enabled,omitempty"`

	// Wan3GuanwangXindaluEnabled 是「万相官网 → wan3-新大陆」改派开关（2026-11-27 起）。
	//
	// 打开：客户请求 wan3.0-video-官网 时，内部改名为 wan3-新大陆
	// （渠道 34 二春 Erchun，上游阿里云 Wan 3.0 新线路），计费仍按官网模型算；
	// 关闭（默认）：请求留在官网渠道。
	//
	// 与 Wan3GuanwangTJEnabled **互斥**：两者都表达「官网这个商品由谁来跑」，
	// 同时打开会让一条请求被两个中间件先后改写。写入任意一个为 true 时，
	// 另一个会被自动置 false（见 With* 构造函数）。
	Wan3GuanwangXindaluEnabled bool `json:"wan3_guanwang_xindalu_enabled,omitempty"`

	// PromoShortOwnEnabled 是「≤短时长阈值 且 9:16 → 自营 sd-seedance-2.0fast」
	// 的开关（2026-11-23 老板口径）。
	//
	// 打开：源模型收到 ≤ short_trigger_seconds（生产 15 秒）且**比例 9:16**、
	// 不带参考音视频/首尾帧、参考图 ≤9 张的请求 → 改派
	// sd-seedance-2.0fast（漫屋 ch20，固定 720p/9:16）；
	// 关闭（默认）：这类请求走同一段的豆包 Fast 分支（seedance-2-0-fast）。
	//
	// 为什么单独一个开关：自营档成本 ¥0.10/秒（对客仍卖 ¥0.20/秒），
	// 但只接 9:16 / 720p / ≤9 张参考图；运营需要能**一手切回来**对比两条
	// 链路的出片效果与失败率，而不是改代码重发。
	//
	// 用 bool 而不是三态指针：全新行为，旧 option JSON 没有这个字段，
	// 解析为零值 false = 不启用，升级当天流量逐字节不变。
	PromoShortOwnEnabled bool `json:"promo_short_own_enabled,omitempty"`

	// PromoShortOwnModel 是自营短档的目标模型（快档 / 标准档二选一，2026-12-05）。
	//
	// 空值 = 默认快档 `sd-seedance-2.0fast`（¥0.10/秒），与加这个字段之前逐字节一致；
	// 显式 `sd-seedance-2.0` = 标准档（¥0.22/秒，画质优先）。
	//
	// 为什么用模型名而不是 bool「是否用标准档」：
	//   - 与 source_overrides.promo_resident_model 同口径，路由层读一个字段、
	//     校验器按名字分派，不需要在两处维护一套平行枚举；
	//   - 将来若再加一档（如只卖整档价的新商品），只写名字即可，不用改结构。
	//
	// ⚠️ 两档能力口径一致（固定 720p / 9:16 / 4–15 秒 / 参考图 ≤9 张），
	// 所以整套闸门对两档同时成立 —— 写入时只需校验名字属于 Tiktok 2.0 族，
	// 不在族里的一律拒绝（否则改派过去会被 adaptor 本地 400）。
	PromoShortOwnModel string `json:"promo_short_own_model,omitempty"`

	// PromoShortFullEnabled 是「≤15 秒 → 豆包标准版 seedance-2-0」的开关
	// （2026-11-25 老板口径）。
	//
	// 打开：源模型收到 ≤15 秒、不带参考音视频/首尾帧、720P（或未指定）的
	// 请求 → 改派 seedance-2-0（漫屋 ch20，固定 720p，4–15 秒）；
	// 关闭（默认）：这类请求走豆包 Fast（seedance-2-0-fast）。
	//
	// ⚠️ 与 PromoShortOwnEnabled **三选一互斥**：两者最多勾一个
	// （本开关打开时自动关闭自营短档，反之亦然），都不勾 → 豆包 Fast。
	// 互斥由 With/Apply 入口保证；读侧还有「自营档先判」的优先级兜底。
	PromoShortFullEnabled bool `json:"promo_short_full_enabled,omitempty"`

	// PromoResidentModel（公共默认值）刻意**不提供**：常驻改派只对特定
	// 源模型生效，一律写在 source_overrides[模型].promo_resident_model。
	// 给一个全局默认会让「任何源模型都没配」变成「全部改派到同一个模型」。

	// Wan3RefVideoHkEnabled 是「带参考视频的万相请求 → hk-wan3」开关（2026-11-20 起）。
	//
	// 打开：官网 / tj / prime-tj 这条万相族上带 `reference_video` 的请求
	// （生成时长 4–15 秒）改派 hk-wan3（渠道 17 有赞）执行 —— hk-wan3
	// **不收参考视频的钱**（上游只按生成秒数计价），而 tj 自 11-20 起会把
	// 参考视频秒数并入计费、官网适配器则是直接把音视频素材丢掉。
	// 关闭：完全不做这件事，请求留在原链路（与加这个开关之前逐字节一致）。
	//
	// ⚠️ 三态指针且 **nil = 默认开启**：与 RefAVCapcutEnabled 同一口径。
	// 理由：这不是价格试验而是**链路纠正** —— 带参考视频的请求留在官网
	// 等于素材被静默丢弃（客户付了钱拿不到带素材的片），留在 tj 会多收
	// 参考视频秒数。默认关闭等于把已知的错交付继续做着。
	//
	// ⚠️ 与 Enabled（促销族规则总开关）无关：不同商品、不同源模型。
	Wan3RefVideoHkEnabled *bool `json:"wan3_ref_video_hk_enabled,omitempty"`

	// T3T5Seedance25Enabled 是「MegaAI T3-flash / T5 → seedance-2-5」改派开关
	// （2026-12-04 起，默认关闭；2026-12-06 源模型收窄为 T3-flash + T5）。
	//
	// 打开：客户请求 T3-seedance-2.5-flash / T5-seedance-2.5（且命中下面那组
	// 时长窗口与每日条数）时，内部改名为 seedance-2-5（漫屋 ch20）执行；
	// 关闭：请求留在 MegaAI 渠道。
	//
	// ⚠️ T3 母本（T3-seedance-2.5）**不在**源集合里：2026-12-06 用户明确只接
	// flash 这个名字；母本在老机既无 abilities 也无渠道，改派它等于让一个
	// 已下线的商品悄悄复活。
	//
	// 计费按客户请求的源模型（T3-flash / T5 都是 ModelPrice 按次计价，
	// quota_type=1），所以改派**不需要**任何倍率补偿 —— 只写 routeOriginModel
	// 让计费口径不漂。
	//
	// 与其它开关**不互斥**：这是另一个商品，开关互不连坐；
	// 也刻意不看 Enabled（促销族规则总开关）。
	//
	// 用 bool 而不是三态指针：这是**全新**开关，旧的生产 option JSON 里没有
	// 这个字段，解析后零值 false = 不改派，升级当天线上流量逐字节不变。
	T3T5Seedance25Enabled bool `json:"t3t5_seedance25_enabled,omitempty"`

	// ─────────── T3-flash / T5 改派的条件：每日条数 + 时长窗口（2026-12-06）───────────
	//
	// 与 kivo 那组（Seedance25KivoMaxPerDay / MinSeconds / MaxSeconds）**同语义、
	// 各自独立**：kivo 是有赞的按秒商品，T3-flash/T5 是 MegaAI 的按次商品，
	// 运营按「条数/时长」调节的是两条不同的成本曲线，共用一个计数器
	// 会让两边互相偷额度。
	//
	// 全部 omitempty：旧的生产 option JSON 里没有这些字段，解析后是零值 ——
	// 0 条 / 0 秒恰好都是「不限」，升级当天行为逐字节不变。

	// T3T5Seedance25MaxPerDay 是 T3-flash / T5 改派的**每日条数上限**。0 = 不限。
	//
	// 计数周期按**豆包额度重置点**（北京时间凌晨 2 点）滚动，不是午夜：
	// 这条配额管的就是「往豆包送多少单」，与豆包自己换额度是同一个周期。
	T3T5Seedance25MaxPerDay int `json:"t3t5_seedance25_max_per_day,omitempty"`

	// T3T5Seedance25RoutedCount 是**本周期**已改派的条数。
	//
	// 与 CountDay 成对使用：读取时若 CountDay 不是当前周期，计数按 0 算
	// （过期计数不需要写库清零，下次改派时自然被覆盖）。
	T3T5Seedance25RoutedCount int `json:"t3t5_seedance25_routed_count,omitempty"`

	// T3T5Seedance25CountDay 是 RoutedCount 所属周期的日期键（"2006-01-02"，
	// 按北京时间 2 点分界）。空串 = 从未计数。
	T3T5Seedance25CountDay string `json:"t3t5_seedance25_count_day,omitempty"`

	// T3T5Seedance25MinSeconds / MaxSeconds 是改派的**时长窗口**（秒，闭区间）。
	//
	// 0 = 该侧不限。两者都 > 0 时必须 min <= max（写入口校验）。
	// 语义：只改派 min <= 秒数 <= max 的请求，其余留在 MegaAI 原链路。
	T3T5Seedance25MinSeconds int `json:"t3t5_seedance25_min_seconds,omitempty"`
	T3T5Seedance25MaxSeconds int `json:"t3t5_seedance25_max_seconds,omitempty"`

	// Seedance25KivoEnabled 是「seedance-2.5-kivo → seedance-2-5」改派开关
	// （2026-12-04 起，默认关闭）。
	//
	// 打开：客户请求 seedance-2.5-kivo（有赞渠道 17）时，内部改名为
	// seedance-2-5（漫屋 ch20）执行；关闭：请求留在有赞渠道。
	//
	// 计费按客户请求的源模型（kivo 与促销族母本同渠道同契约，按次 quota_type=1），
	// 所以改派不写任何倍率，只写 routeOriginModel 让计费口径不漂。
	//
	// 与 T3T5Seedance25Enabled **不互斥**：只是目标模型相同，源商品/源渠道/
	// 经营判断都不同，两个按钮互不连坐；也刻意不看 Enabled。
	//
	// 用 bool 而不是三态指针：全新开关，旧的生产 option JSON 里没有这个字段，
	// 解析后零值 false = 不改派，升级当天线上流量逐字节不变。
	Seedance25KivoEnabled bool `json:"seedance25_kivo_enabled,omitempty"`

	// Seedance25KivoMaxPerDay 是 kivo 改派的**每日条数上限**（2026-12-04 用户需求）。
	// 0 = 不限（旧 option JSON 里没有这个字段，解析后零值 = 不限，
	// 升级当天线上行为逐字节不变）。
	//
	// 计数周期按**豆包额度重置点**（北京时间凌晨 2 点）滚动，不是午夜：
	// 这条配额管的就是「往豆包送多少单」，与豆包自己换额度是同一个周期。
	// 按午夜滚动会出现「凌晨 0-2 点用掉新配额、2 点上游才重置」的错位 ——
	// 运营看到「今天还没满」而实际豆包额度已经用光。
	Seedance25KivoMaxPerDay int `json:"seedance25_kivo_max_per_day,omitempty"`

	// Seedance25KivoRoutedCount 是**本周期**已改派的条数。
	//
	// 与 Seedance25KivoCountDay 成对使用：读取时若 CountDay 不是当前周期，
	// 计数按 0 算（过期计数不需要写库清零，下次改派时自然被覆盖）。
	Seedance25KivoRoutedCount int `json:"seedance25_kivo_routed_count,omitempty"`

	// Seedance25KivoCountDay 是 RoutedCount 所属周期的日期键（"2006-01-02"，
	// 按北京时间 2 点分界）。空串 = 从未计数。
	Seedance25KivoCountDay string `json:"seedance25_kivo_count_day,omitempty"`

	// Seedance25KivoMinSeconds / MaxSeconds 是改派的**时长窗口**（秒，2026-12-04）。
	//
	// 0 = 该侧不限。两者都 > 0 时必须 min <= max（写入口校验）。
	// 语义是闭区间：只改派 min <= 秒数 <= max 的请求，其余留在有赞原链路。
	//
	// 为什么需要：运营想控制「只把长单（贵单）送去豆包」或「只把短单送去」——
	// 豆包的额度与自己渠道的成本结构不同，这个窗口是按批次调节的唯一旋钮。
	Seedance25KivoMinSeconds int `json:"seedance25_kivo_min_seconds,omitempty"`
	Seedance25KivoMaxSeconds int `json:"seedance25_kivo_max_seconds,omitempty"`

	// Seedance25KivoFlashEnabled 是 kivo 的**第二个**改派目标开关（2026-12-04 用户需求）：
	// seedance-2.5-kivo → T3-seedance-2.5-flash（MegaAI，按次 ¥4.8）。
	//
	// ⚠️ 与 Seedance25KivoEnabled（豆包 seedance-2-5）**互斥**：kivo 只有一条改派路，
	// 打开一个必须关掉另一个（写入口的 With 构造函数保证）。两个都开会让
	// 「到底送哪条链路」变成看代码顺序才知道的事。
	//
	// 用 bool 而不是三态指针：全新开关，旧 option JSON 里没有这个字段，
	// 解析后零值 false = 不改派，升级当天线上流量逐字节不变。
	Seedance25KivoFlashEnabled bool `json:"seedance25_kivo_flash_enabled,omitempty"`

	// Seedance25KivoFlashMinSeconds / MaxSeconds 是 flash 那一路的时长窗口
	// （秒，闭区间，0 = 该侧不限）。与豆包那一路的窗口**各自独立**：
	// 两条链路的成本结构不同，运营要能分别框定期望的时长区间。
	Seedance25KivoFlashMinSeconds int `json:"seedance25_kivo_flash_min_seconds,omitempty"`
	Seedance25KivoFlashMaxSeconds int `json:"seedance25_kivo_flash_max_seconds,omitempty"`

	// Wan3HkWan3TjEnabled 是「hk-wan3 → 客美 tj」改派开关（2026-11-22 起）。
	//
	// 打开：请求 hk-wan3 且**不带参考视频**时，内部改名为 wan3.0-video-tj
	// （渠道 32 客美），计费仍按 hk-wan3 算；
	// 关闭（默认）：请求留在 hk-wan3，行为与改造前逐字节一致。
	//
	// 带参考视频的请求不改派：客美会把参考视频秒数并入计费，hk-wan3 不收。
	//
	// 用 bool 而不是三态指针：全新开关，旧 option JSON 里没有这个字段，
	// 零值 false = 不改派，升级当天线上流量逐字节不变。
	Wan3HkWan3TjEnabled bool `json:"wan3_hk_wan3_tj_enabled,omitempty"`

	// TiktokFastRerouteEnabled 是「sd-seedance-2.0fast → 标准档 / Mini 档」的
	// **手动改派**总开关（2026-12-19 老板口径）。
	//
	// 打开：请求 sd-seedance-2.0fast（漫屋 ch20 的 TikTok Fast 档，实测排队慢）
	// → 内部改名为 TiktokFastRerouteTarget 指定的档位执行，计费**仍按
	// sd-seedance-2.0fast**（客户买哪档就付哪档的钱，改派是我们自己的调度）；
	// 关闭（默认）：请求原样留在 fast 档，与加这个开关之前逐字节一致。
	//
	// 与请求级参数的关系：请求体 metadata.route_target / route_target 传了
	// 合法目标时**以请求为准**（逐单覆盖），本开关只管「没传时默认走哪」。
	// 两者都没给 = 不改派。
	//
	// 用 bool 而不是三态指针：全新开关，旧 option JSON 没有这个字段，
	// 零值 false = 不改派，升级当天线上流量逐字节不变。
	TiktokFastRerouteEnabled bool `json:"tiktok_fast_reroute_enabled,omitempty"`

	// TiktokFastRerouteTarget 是手动改派的目标档位。
	//
	// 允许值（写入时按名字精确校验，不在集合里一律置空）：
	//   ""                     = 未设置（不按开关改派）
	//   "sd-seedance-2.0"     = TikTok 标准档（同平台同画幅口径，¥0.22/秒）
	//   "sd-seedance-2.0mini" = 豆包 2.0 Mini（跨平台：480p/720p、4–15 秒、参考图 ≤9）
	//
	// ⚠️ 目标必须是漫屋 ch20 的在售模型；路由层还会按目标能力再闸一遍
	// （不满足就留在 fast，绝不静默降级或丢素材）。
	TiktokFastRerouteTarget string `json:"tiktok_fast_reroute_target,omitempty"`

	// Promo25ManualEnabled / Promo25ManualTarget 是「seedance2.5-特惠 手动优先路由」
	// 的独立开关与目标（2026-12-25）。与 TiktokFastReroute* 完全解耦：默认关闭，
	// 升级当天存量配置不含这两个字段，线上行为逐字节不变。详见 promo25_manual.go。
	Promo25ManualEnabled bool   `json:"promo25_manual_enabled,omitempty"`
	Promo25ManualTarget  string `json:"promo25_manual_target,omitempty"`

	// Seedance20FastDoubaoEnabled 是「seedance-2.0fast 优先走豆包官网，关掉后直走 m1」
	// 的开关（2026-12-22 用户口径）。
	//
	// 打开（**默认**）：seedance-2.0fast → 豆包官网 Fast（manwu ch20）；提交失败
	// （确定未受理的上游 4xx）由 controller 兑底**再试一次**
	// seedance-2.0-fast-m1（MegaAI ch33），客户账单不变（同价同档）。
	// 关闭：中间件把执行模型直接改成 seedance-2.0-fast-m1，豆包一个请求都不发。
	//
	// 对客计费/展示一律按 seedance-2.0fast 口径（480p ¥0.11、720p ¥0.18 元每秒）。
	//
	// ⚠️ 必须是三态指针：bool 的零值 false 会让「升级当天没配过」被当成
	// 「豆包被关掉」，全站 seedance-2.0fast 静默改走 m1。nil = 默认开。
	Seedance20FastDoubaoEnabled *bool `json:"seedance_20_fast_doubao_enabled,omitempty"`

	// Seedance20StdDoubaoEnabled 是「seedance-2-0（豆包 2.0 标准版）优先走豆包官网，
	// 关掉后直走 m1」的开关（2026-12-22 用户口径「同样的」）。
	//
	// 打开（**默认**）：seedance-2-0 → 豆包官网标准版（manwu ch20）；提交失败
	// （确定未受理的 4xx）由 controller 兜底**再试一次** seedance-2.0-m1（MegaAI ch33）。
	// 关闭：中间件把执行模型直接改成 seedance-2.0-m1，豆包一个请求都不发。
	//
	// 对客计费/展示一律按 seedance-2-0 口径（480p ¥0.13、720p ¥0.25 元每秒）。
	//
	// ⚠️ 与 fast 档那个开关**互相独立**：两档的上下游成本不同（fast 0.07/0.14、
	// 标准 0.09/0.19），停一条不该连坐另一条。
	// ⚠️ 三态指针，nil = 默认开（理由同 Seedance20FastDoubaoEnabled）。
	Seedance20StdDoubaoEnabled *bool `json:"seedance_20_std_doubao_enabled,omitempty"`

	// Seedance26FlashYouzanEnabled 是「seedance-2.6-flash 的 720P/1080P 优先走
	// 有赞 z-seedance-2.6（ch17），关掉后留在 MegaAI m1」的开关（2026-12-29）。
	//
	// 打开（**默认**）：720P/1080P → 有赞 ch17（上游 o-seedance-2.6-flash）；
	//   480P / 未指定仍走 MegaAI seedance-2.6-flash-m1（有赞没有 480P 档）。
	// 关闭：720P/1080P 也不再改派有赞，全部留在 MegaAI m1；有赞停接单时
	//   一键应急切换，不重发已受理的任务、不做二次兜底。
	//
	// 对客计费/展示一律按 seedance-2.6-flash 口径。
	// ⚠️ 三态指针，nil = 默认开（理由同 Seedance20FastDoubaoEnabled）。
	Seedance26FlashYouzanEnabled *bool `json:"seedance_26_flash_youzan_enabled,omitempty"`

	// Seedance26FlashYouzanTarget 是 720P/1080P 的主执行目标
	// （z-seedance-2.6 / z-seedance-2.6-flash-720p-promo / seedance-2.6-flash-m1）。
	// 空 = 默认 z-seedance-2.6；选 m1 等价于关掉有赞优先。
	Seedance26FlashYouzanTarget string `json:"seedance_26_flash_youzan_target,omitempty"`

	// UpdatedAt 最近一次修改的 Unix 时间戳，0 表示从未改过。
	UpdatedAt int64 `json:"updated_at"`
}

// SourceOverride 是「按源模型分别配置」的目标模型覆盖。
//
// 语义：**只覆盖非空字段**。空字段 = 沿用 Policy 上的公共字段。
// 这样配一条「只改时长目标」的覆盖不会把比例/首尾帧目标清空。
type SourceOverride struct {
	// TargetModel 覆盖规则一（时长）的目标模型。
	TargetModel string `json:"target_model,omitempty"`
	// RatioTargetModel 覆盖规则二（比例）的目标模型。
	RatioTargetModel string `json:"ratio_target_model,omitempty"`
	// FramesTargetModel 覆盖规则三（首尾帧）的目标模型。
	FramesTargetModel string `json:"frames_target_model,omitempty"`
	// ShortTargetModel 覆盖规则六（短时长分流）的目标模型。
	ShortTargetModel string `json:"short_target_model,omitempty"`

	// EcommerceTargetModel 覆盖规则七（电商内容 → CapCut）的目标模型。
	EcommerceTargetModel string `json:"ecommerce_target_model,omitempty"`

	// SecondsRuleEnabled 是该源模型专属的「按时长改派」开关（2026-11-03 起）。
	//
	// 语义：
	//   - nil（配置里没写这个字段）= **默认开启**，行为与加这个字段之前逐字节一致；
	//   - 显式 false = 该源模型的规则一不改派，请求留在自己的常驻链路；
	//   - 显式 true = 明确开启（用于把别人关掉的开关改回来）。
	//
	// 为什么用指针而不是 bool：必须是三态。用 bool 会让「没配」和「配了 false」
	// 无法区分 —— 旧的生产 option 里没有这个字段，解析后是 false，
	// 若把它当作「关掉」，升级当天就会静默停掉全站 30 秒改派，而且没有任何报错。
	//
	// 为什么要按源模型分：促销族两个成员的经营口径不同（母本按秒、活动版按次），
	// 母本改派豆包是纯赚差价，活动版改派豆包会贴钱。老板需要能**只停一个**，
	// 而全局的 SecondsRulePausedUntil 一停就是两个一起停。
	SecondsRuleEnabled *bool `json:"seconds_rule_enabled,omitempty"`

	// RatioRuleEnabled 是该源模型专属的「按比例改派」开关（2026-11-11 起）。
	//
	// 语义与 SecondsRuleEnabled 完全一致（三态指针）：
	//   - nil（配置里没写这个字段）= **默认开启**，行为与加这个字段之前逐字节一致；
	//   - 显式 false = 该源模型的规则二不改派，请求留在自己的常驻链路；
	//   - 显式 true = 明确开启（用于把别人关掉的开关改回来）。
	//
	// 为什么需要它：老板 2026-11-11 要求「只取消 seedance2.5-特惠 → 心笔 的
	// 9:16 改派，别的模型路由到心笔的不变」。公共 ratio_target_model 一改就是
	// 所有源模型一起改，source_overrides[ratio_target_model] 为空又会回落公共值
	// （现有字段做不到按源关闭）—— 只有独立开关才能「只停一个、默认全开」。
	RatioRuleEnabled *bool `json:"ratio_rule_enabled,omitempty"`

	// FailoverAfterDoubaoEnabled 是该源模型专属的「改派到豆包后是否继续
	// 降级到班车」开关（2026-11-11 起）。
	//
	// 语义与上面两个开关一致（三态指针）：
	//   - nil（配置里没写这个字段）= **默认开启**，行为与加这个字段之前逐字节一致；
	//   - 显式 false = 该源模型被规则一改派到豆包后，即使豆包链路不可用，
	//     也**不再**继续降级到班车 —— 请求留在豆包，由它自己失败/退款；
	//   - 显式 true = 明确开启（用于把别人关掉的开关改回来）。
	//
	// 只影响**规则一改派之后的第二段降级**，不影响规则五的顶层判定：
	// 客户直接请求 seedance-2-5 时（failover_source_model 本身），
	// 仍按公共 failover 配置降级到班车。
	//
	// 为什么需要它：活动版与母本同渠道常驻有赞、豆包只是兜底，而班车的成本口径与
	// 交付形态都不同 —— 2026-11-11 要求活动版只走「有赞（常驻）→ 豆包（兜底）」，
	// 不要再落到班车。公共 failover 配置一改就是所有源模型一起改
	// （母本的豆包→班车降级链必须保留），所以必须按源模型独立开关。
	FailoverAfterDoubaoEnabled *bool `json:"failover_after_doubao_enabled,omitempty"`

	// ShortRuleEnabled 是该源模型专属的「短时长分流」开关（2026-11-13 起）。
	//
	// 语义与另外三个开关一致（三态指针）：
	//   - nil（配置里没写这个字段）= **默认开启**，行为与加这个字段之前逐字节一致；
	//   - 显式 false = 该源模型的规则六不分流，请求留在自己的常驻链路；
	//   - 显式 true = 明确开启（用于把别人关掉的开关改回来）。
	//
	// 为什么需要按源模型分：促销族两个成员的计费口径不同（母本按秒、活动版按次），
	// 短任务分流对母本是调度优化、对活动版可能改变一口价的成本结构 ——
	// 老板需要能**只停一个**。公共 short_target_model 一改就是所有源模型一起改。
	ShortRuleEnabled *bool `json:"short_rule_enabled,omitempty"`

	// EcommerceRuleEnabled 是该源模型专属的「电商内容改派」开关（2026-11-14 起）。
	//
	// 语义与上面四个开关一致（三态指针）：
	//   - nil（配置里没写这个字段）= **默认开启**，行为与加这个字段之前逐字节一致；
	//   - 显式 false = 该源模型的规则七不改派，请求留在自己的常驻链路；
	//   - 显式 true = 明确开启（用于把别人关掉的开关改回来）。
	//
	// 为什么需要按源模型分：促销族两个成员的经营口径不同（母本按秒、活动版按次），
	// 电商流量导到 CapCut 快档对两者的成本收益不一样 ——
	// 老板需要能**只停一个**。公共 ecommerce_enabled 一改就是所有源模型一起改。
	EcommerceRuleEnabled *bool `json:"ecommerce_rule_enabled,omitempty"`

	// FramesRuleEnabled 是该源模型专属的「首尾帧改派」开关（2026-11-20 起）。
	//
	// 语义与上面几个开关一致（三态指针）：nil = 默认开启，显式 false = 只停这个源模型。
	//
	// 为什么现在需要它：规则三原本是**能力补位** —— 有赞链路不收首尾帧，
	// 只有 wan3 直连能跑，所以带首尾帧的请求一律改派。2026-11-20 促销族母本
	// 换成 mw-sd2.5-flash 后，它自己支持首尾帧，这条改派反而把请求从
	// 「能跑的上游」拉走了。但 wan3.0-video 直连仍不支持首尾帧，规则三对
	// 它依然必要 —— 所以只能按源模型关，不能动全局。
	FramesRuleEnabled *bool `json:"frames_rule_enabled,omitempty"`

	// RefAVRuleEnabled 是该源模型专属的「音视频参考改派」开关（2026-11-20 起）。
	//
	// 语义同上：nil = 默认开启，显式 false = 只停这个源模型。
	//
	// 与 FramesRuleEnabled 同一背景：规则九是给「源链路仅收参考图」补位的，
	// mw-sd2.5-flash 支持 5 视频 + 5 音频，促销族不再需要改派 CapCut。
	RefAVRuleEnabled *bool `json:"ref_av_rule_enabled,omitempty"`

	// PromoResidentModel 是该源模型的**常驻改派目标**（2026-11-23 起）。
	//
	// 语义：前面所有规则都没命中（带参考视频/音频、带首尾帧、未传时长…）时，
	// 把请求改派到这个模型执行；计费仍按源模型。空 = 不改派，走源链路。
	//
	// 为什么用「模型名」而不是 bool：只有母本（特惠）常驻客美 tj，
	// 活动版（按次 ¥4.5/次）必须留在自己的链路。用字段表达，活动版不配就
	// 天然不受影响，不需要在中间件里写死模型名。
	PromoResidentModel string `json:"promo_resident_model,omitempty"`

	// SecondsTriggerSeconds 是规则一（时长改派）对该源模型的**时长下界**：
	// 只有「秒数 > 该值」才改派（2026-11-23 起）。
	//
	// 0 = 不设下界（沿用 2026-11-20 口径：不带参考音视频就改派），
	// 所以活动版不配这个字段时行为逐字节不变。
	SecondsTriggerSeconds int `json:"seconds_trigger_seconds,omitempty"`

	// PromoShortOwnEnabled 是三态开关：nil = 跟随全局，显式 false = 只停这个源模型。
	PromoShortOwnEnabled *bool `json:"promo_short_own_enabled,omitempty"`

	// PromoShortFullEnabled 同口径：nil = 跟随全局，显式 false = 只停这个源模型的满血档。
	PromoShortFullEnabled *bool `json:"promo_short_full_enabled,omitempty"`
}

// overrideFor 返回「这个源模型的专属覆盖」以及是否存在。
//
// ⚠️ 键要 Trim 后比对：生产上真出现过带空格的模型名（model/log.go 里记着
// 同一个事故），配置侧和请求侧都要 Trim —— 否则「配了却不生效」且没有任何报错。
func (p Policy) overrideFor(sourceModel string) (SourceOverride, bool) {
	trimmed := trimModelName(sourceModel)
	if trimmed == "" {
		return SourceOverride{}, false
	}
	if override, ok := p.SourceOverrides[trimmed]; ok {
		return override, true
	}
	for key, override := range p.SourceOverrides {
		if trimModelName(key) == trimmed {
			return override, true
		}
	}
	return SourceOverride{}, false
}

// secondsRuleEnabledFor 判断该源模型的「按时长改派」是否被单独关掉。
//
// 默认（没配覆盖、或覆盖里没写这个字段）= 开启。
func (p Policy) secondsRuleEnabledFor(sourceModel string) bool {
	override, ok := p.overrideFor(sourceModel)
	if !ok || override.SecondsRuleEnabled == nil {
		return true
	}
	return *override.SecondsRuleEnabled
}

// ratioRuleEnabledFor 判断该源模型的「按比例改派」是否被单独关掉。
//
// 默认（没配覆盖、或覆盖里没写这个字段）= 开启，与 secondsRuleEnabledFor 同口径。
func (p Policy) ratioRuleEnabledFor(sourceModel string) bool {
	override, ok := p.overrideFor(sourceModel)
	if !ok || override.RatioRuleEnabled == nil {
		return true
	}
	return *override.RatioRuleEnabled
}

// failoverAfterDoubaoEnabledFor 判断该源模型的「改派到豆包后继续降级」
// 是否被单独关掉。默认 = 开启（三态指针 nil）。
func (p Policy) failoverAfterDoubaoEnabledFor(sourceModel string) bool {
	override, ok := p.overrideFor(sourceModel)
	if !ok || override.FailoverAfterDoubaoEnabled == nil {
		return true
	}
	return *override.FailoverAfterDoubaoEnabled
}

// shortRuleEnabledFor 判断该源模型的「短时长分流」是否被单独关掉。
//
// 默认（没配覆盖、或覆盖里没写这个字段）= 开启，与另外三个开关同口径。
func (p Policy) shortRuleEnabledFor(sourceModel string) bool {
	override, ok := p.overrideFor(sourceModel)
	if !ok || override.ShortRuleEnabled == nil {
		return true
	}
	return *override.ShortRuleEnabled
}

// DefaultShortTriggerSeconds 是规则六的默认时长阈值（秒）。
//
// 10 秒来自老板 2026-11-13 的原话「小于等于 10 秒以下的任务就去这个标准模型」。
// 导出是为了让前端/文档引用同一个事实源 —— 前端写死一个 10、后端写死另一个，
// 改阈值时必有一边漏改。
const DefaultShortTriggerSeconds = 10

// shortTriggerSeconds 返回规则六实际生效的阈值（配置值优先，0 用默认）。
func (p Policy) shortTriggerSeconds() int {
	if p.ShortTriggerSeconds > 0 {
		return p.ShortTriggerSeconds
	}
	return DefaultShortTriggerSeconds
}

// ShortTriggerSecondsOrDefault 返回规则六实际生效的阈值（配置值优先，0 → 默认 10）。
//
// 供中间件打日志用：日志里写「≤ 10 秒」才有排查价值，写「≤ 0 秒」只会误导。
func (p Policy) ShortTriggerSecondsOrDefault() int {
	return p.shortTriggerSeconds()
}

// WithinShortTrigger 判断请求时长是否落在规则六的分流区间内。
//
// 语义是**小于等于**（闭区间）：阈值 10 时，10 秒命中、11 秒不命中。
//
// 历史上与规则一的「时长 > 阈值」互补；规则一 2026-11-20 改口径后时长已是
// 规则六独占的判定维度，这里不需要再考虑与规则一的分界。
//
// 时长 <= 0 一律不命中：0 秒不是「很短的任务」，而是客户没填或填错了 ——
// 拿它去触发改派等于替客户猜意图。
func (p Policy) WithinShortTrigger(seconds int) bool {
	if seconds <= 0 {
		return false
	}
	return seconds <= p.shortTriggerSeconds()
}

// targetFor 返回「这个源模型实际生效的目标模型名」。
//
// 三级回落：源模型专属覆盖 → 公共字段 → 空串。
// 为什么要三级：源模型专属覆盖只覆盖它配了的字段（比如只配了 TargetModel），
// 没配的字段仍要用公共值 —— 否则「只给活动版换时长兜底」会把比例规则
// 一起关掉，那是配置外的副作用。
//
// ⚠️ 覆盖表的键也要 Trim：配置里的 " seedance2.5-活动 " 与请求里的
// "seedance2.5-活动" 必须匹配得上 —— 生产上真出现过带空格的模型名
// （model/log.go 里记着同一个事故），配置侧和请求侧都要 Trim。
func (p Policy) targetFor(sourceModel, field string) string {
	trimmed := trimModelName(sourceModel)
	if trimmed == "" {
		return ""
	}
	override, ok := p.overrideFor(trimmed)
	if !ok {
		return ""
	}
	switch field {
	case fieldTarget:
		return override.TargetModel
	case fieldRatio:
		return override.RatioTargetModel
	case fieldFrames:
		return override.FramesTargetModel
	case fieldShort:
		return override.ShortTargetModel
	case fieldEcommerce:
		return override.EcommerceTargetModel
	}
	return ""
}

// 四条规则的字段名。用常量而不是裸字符串，避免调用点写错字段名后
// 静默取到空值（那会让规则「配了却不生效」，且没有任何报错）。
const (
	fieldTarget    = "target_model"
	fieldRatio     = "ratio_target_model"
	fieldFrames    = "frames_target_model"
	fieldShort     = "short_target_model"
	fieldEcommerce = "ecommerce_target_model"
)

// trimModelName 去掉首尾空格，与 IsSourceModel 的口径保持一致。
func trimModelName(name string) string {
	return strings.TrimSpace(name)
}

// defaultPolicy 与「不做这个路由」等价：开关关、模型名为空。
//
// ⚠️ 默认值必须让路由**完全不生效**：没有这个 option 时（或者 option 被删了），
// Get() 返回这里的内容，中间件直接放行 —— 行为与改造前逐字节一致。
func defaultPolicy() Policy {
	return Policy{
		Enabled:           false,
		SourceModel:       "",
		TargetModel:       "",
		TriggerSeconds:    0,
		RatioTargetModel:  "",
		TriggerRatio:      "",
		FramesTargetModel: "",
	}
}

var (
	mu      sync.RWMutex
	current = defaultPolicy()
)

// Get 返回当前策略的深拷贝，调用方随便改都不会影响全局状态。
func Get() Policy {
	mu.RLock()
	defer mu.RUnlock()
	return clonePolicy(current)
}

// MarshalJSONString 把当前策略序列化成 JSON（写回 option 用）。
func MarshalJSONString() string {
	mu.RLock()
	defer mu.RUnlock()
	encoded, err := common.Marshal(current)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// WithSecondsRulePausedUntil 返回一份「规则一暂停到 until」的策略副本。
//
// 纯函数，**不落库** —— 落库由调用方用 model.UpdateOption(OptionKey, json) 完成，
// 走的是正常的 option 分发链路（updateOptionMap → UpdateFromJSONString）。
// 把「怎么改」收敛在这里，controller 就不需要知道字段名，将来加字段也不用改两处。
//
// until 传 0 表示取消暂停（恢复）。
func WithSecondsRulePausedUntil(until int64) Policy {
	mu.RLock()
	defer mu.RUnlock()
	out := clonePolicy(current)
	out.SecondsRulePausedUntil = until
	out.UpdatedAt = nowUnix()
	return out
}

// SourceSwitchState 是「按源模型的按时长改派开关」快照，给管理后台展示用。
//
// 为什么要有这个结构而不是直接吐 map：运营在后台看到的是「哪一个模型被关了」，
// 不是一堆布尔值。带上 target_model 才能看出「关了之后这些请求会留在哪条链路」。
type SourceSwitchState struct {
	SourceModel        string `json:"source_model"`
	SecondsRuleEnabled bool   `json:"seconds_rule_enabled"`
	TargetModel        string `json:"target_model"`
}

// SourceSwitchStates 返回全部源模型的改派开关快照（按配置顺序去重）。
func SourceSwitchStates() []SourceSwitchState {
	mu.RLock()
	defer mu.RUnlock()
	sources := current.allSourceModels()
	out := make([]SourceSwitchState, 0, len(sources))
	for _, source := range sources {
		out = append(out, SourceSwitchState{
			SourceModel:        source,
			SecondsRuleEnabled: current.secondsRuleEnabledFor(source),
			TargetModel:        current.TargetModelFor(source),
		})
	}
	return out
}

// WithSourceSecondsRuleEnabled 返回「把某个源模型的按时长改派开关设成 enabled」的策略副本。
//
// 纯函数，**不落库** —— 落库由调用方用 model.UpdateOption(OptionKey, json) 完成，
// 与 WithSecondsRulePausedUntil 同一套做法。
//
// ⚠️ 只接受**已配置的源模型**：拼错一个模型名就静默什么都不做，
// 比报错更难发现（运营以为关了，实际没有）。
func WithSourceSecondsRuleEnabled(sourceModel string, enabled bool) (Policy, error) {
	trimmed := trimModelName(sourceModel)
	if trimmed == "" {
		return Policy{}, errors.New("source model is required")
	}
	mu.RLock()
	known := current.IsSourceModel(trimmed)
	var out Policy
	if known {
		out = clonePolicy(current)
	}
	mu.RUnlock()
	if !known {
		return Policy{}, fmt.Errorf("unknown source model: %s", trimmed)
	}

	// 沿用配置里已有的键（可能带空格），没有就新建。
	key := trimmed
	for existing := range out.SourceOverrides {
		if trimModelName(existing) == trimmed {
			key = existing
			break
		}
	}
	if out.SourceOverrides == nil {
		out.SourceOverrides = make(map[string]SourceOverride, 1)
	}
	override := out.SourceOverrides[key]
	value := enabled
	override.SecondsRuleEnabled = &value
	out.SourceOverrides[key] = override
	out.UpdatedAt = nowUnix()
	return out, nil
}

// UpdateFromJSONString 用管理员提交的 JSON 覆盖策略。
//
// 开启路由的**必要条件**：至少有一条规则配全。
//   - 规则一配全 = 源模型名 + 目标模型名 + 触发时长三者都有值；
//   - 规则二配全 = 源模型名 + 比例目标模型 + 触发比例三者都有值；
//   - 规则三配全 = 源模型名 + 首尾帧目标模型两者都有值（触发条件不可配）。
//
// 「源模型名」可以是单值（source_model）或多值（source_models），任一非空即算配了。
//
// 「目标模型名」既可以是公共字段，也可以由 source_overrides 按源模型单独配置 ——
// 只要**至少有一个源模型**能配全某条规则，整条策略就算配全。
//
// 一条都没配全就当作没开（Enabled 置 false）—— 宁可不开也不要半开，
// 半开的状态（比如 target_model 为空）会把请求改写成一个空模型名，线上直接全挂。
func UpdateFromJSONString(jsonStr string) error {
	var parsed Policy
	if err := common.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		return err
	}
	if parsed.Enabled {
		if !parsed.anyRuleReady() {
			parsed.Enabled = false
		}
	}
	// sd-seedance-2.0fast 手动改派：目标只能是漫屋在售的两个档。
	// 非法值清空并关开关，不留在库里 —— 否则路由层每天都会拿到一个
	// “看起来配了、实际永远不生效”的目标，排查时误导人。
	if target := NormalizeTiktokFastRerouteTarget(parsed.TiktokFastRerouteTarget); target == "" {
		parsed.TiktokFastRerouteTarget = ""
		if parsed.TiktokFastRerouteEnabled {
			parsed.TiktokFastRerouteEnabled = false
		}
	} else {
		parsed.TiktokFastRerouteTarget = target
	}
	// 2.5 特惠手动优先路由同理：非法目标清空并关开关，不留「看着配了却不生效」的值。
	if target := NormalizePromo25ManualTarget(parsed.Promo25ManualTarget); target == "" {
		parsed.Promo25ManualTarget = ""
		if parsed.Promo25ManualEnabled {
			parsed.Promo25ManualEnabled = false
		}
	} else {
		parsed.Promo25ManualTarget = target
	}
	// 规则六的阈值归一：配了目标模型就落一个明确的阈值，别把「没配」留在字段里。
	//
	// 为什么要写进字段而不是只在读取时兜底：后台与 option JSON 都直接展示这个字段，
	// 留着 0 会让运营看到「阈值 0 秒」—— 那与「默认 10 秒」是两种完全不同的语义，
	// 而且改一次别的东西再把配置写回时，0 会被原样持久化，越看越像关着。
	// 只在**配了目标模型**时归一：没配规则六的策略不该凭空长出一个 10。
	if parsed.hasShortTarget() && parsed.ShortTriggerSeconds <= 0 {
		parsed.ShortTriggerSeconds = DefaultShortTriggerSeconds
	}
	mu.Lock()
	defer mu.Unlock()
	current = parsed
	return nil
}

// hasShortTarget 判断策略里是否配了规则六的目标模型（公共字段或任一源模型覆盖）。
func (p Policy) hasShortTarget() bool {
	if trimModelName(p.ShortTargetModel) != "" {
		return true
	}
	for _, source := range p.allSourceModels() {
		if trimModelName(p.ShortTargetModelFor(source)) != "" {
			return true
		}
	}
	return false
}

// anyRuleReady 判断「至少有一条规则对至少一个源模型配全」。
//
// 为什么要按源模型逐个判：策略改成按源模型分别配置后，
// 公共字段可能全空（每个源模型各有各的目标），
// 只看公共字段会误判成「一条都没配全」而把路由整个关掉。
func (p Policy) anyRuleReady() bool {
	if failoverRuleReady(p) {
		return true
	}
	// 规则八（全量兜底）不依赖 Enabled、也不需要目标名/触发值，
	// 只打开它也算「策略配全了」—— 否则「只开应急开关」会被判成
	// 「一条都没配全」，路由被整体关掉，开关亮着却一点反应都没有。
	if totalFallbackConfigured(p) {
		return true
	}
	// 规则十（seedance-2-5 → 豆包 Fast）：源模型独立于 source_models，
	// 只打开这一个按钮也必须算「策略可用」，否则整体路由被短路。
	if DoubaoFastShortReadyFor(p, DefaultDoubaoFastSourceModel) {
		return true
	}
	for _, source := range p.allSourceModels() {
		if secondsRuleConfiguredFor(p, source) ||
			ratioRuleConfiguredFor(p, source) ||
			framesRuleReadyFor(p, source) ||
			shortRuleConfiguredFor(p, source) ||
			// 规则七（电商内容 → CapCut）：只配总开关就算配全 ——
			// 目标模型有默认值（cp-seedance-2.5），不需要运营先配目标名。
			ecommerceConfiguredFor(p, source) ||
			// 规则六第三分支（CapCut 满血档）：与前两条分支独立 ——
			// 只打开它而心笔/有赞都关着时，中间件不能被短路。
			shortCapcutReadyFor(p, source) ||
			// 规则六第四分支（豆包 Fast）：2026-11-18 起特惠短请求的唯一出口，
			// 只打开这一个按钮也必须算「策略可用」，否则整体路由被短路。
			shortFastReadyFor(p, source) ||
			// 有赞兜底不依赖 short_target_model（心笔目标）：两个按钮独立配置，
			// 只打开有赞按钮也必须算「策略可用」，否则中间件会被整体短路。
			shortYouzanReadyFor(p, source) {
			return true
		}
	}
	return false
}

// ecommerceConfiguredFor 判断「规则七对某个源模型是否配全」（不看按源模型开关）。
//
// 与其它规则的「configured 那一份」分工一致：供 anyRuleReady 判断
// 「整份策略配全了没有」；叠加开关的 ready 那一份决定「要不要真的改派」。
//
// 必要条件只有两个：整份策略开着 + 该源模型在源列表里 ——
// 目标模型有默认值，不需要运营先配目标名。
func ecommerceConfiguredFor(p Policy, sourceModel string) bool {
	return p.Enabled && p.hasSourceModel() && p.EcommerceEnabled
}

// PrimarySourceModel 返回「主源模型名」。
//
// 多源场景（SourceModel 单值 + SourceModels 数组）下，两个字段可能都配着，
// 这里按「SourceModel 优先，没有就取 SourceModels 第一个」的顺序给一个代表。
//
// 用途：管理后台展示「这条规则的默认目标模型」这类**展示性**取值。
// 真正决定改派目标的是各源模型自己的覆盖（见 targetFor），
// 展示用的代表值与实际生效值不一致时，运营会按错的目标去核对 ——
// 所以展示时必须明说「这是默认目标」。
func (p Policy) PrimarySourceModel() string {
	if trimmed := trimModelName(p.SourceModel); trimmed != "" {
		return trimmed
	}
	for _, name := range p.SourceModels {
		if trimmed := trimModelName(name); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// allSourceModels 返回策略涉及的全部源模型名（单值 + 多值，去重去空）。
func (p Policy) allSourceModels() []string {
	out := make([]string, 0, len(p.SourceModels)+1)
	seen := make(map[string]bool, len(p.SourceModels)+1)
	appendName := func(name string) {
		trimmed := trimModelName(name)
		if trimmed == "" || seen[trimmed] {
			return
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	appendName(p.SourceModel)
	for _, name := range p.SourceModels {
		appendName(name)
	}
	return out
}

// ─────────── sd-seedance-2.0fast 手动改派（2026-12-19 老板口径）───────────
//
// 背景：sd-seedance-2.0fast（漫屋 ch20 的 TikTok Fast 档，¥0.10/秒）实测排队慢，
// 运营希望把它的单**手动**改派到同渠道的 TikTok 标准档或豆包 2.0 Mini。
//
// 与其它规则的区别：那批是**自动条件**触发（时长/比例/素材满足就改派），
// 这批是**人工选择** —— 要么后台开关指定默认目标，要么客户端逐单传
// route_target。两条入口共存时**请求级优先**。
//
// 计费不动：改派后仍按客户请求的源模型 sd-seedance-2.0fast 计费。
const (
	// TiktokFastRerouteSourceModel 是改派的源商品（唯一）。
	TiktokFastRerouteSourceModel = "sd-seedance-2.0fast"
	// TiktokFastRerouteTargetStandard 是 TikTok 标准档（同平台，能力口径与 fast 一致）。
	TiktokFastRerouteTargetStandard = "sd-seedance-2.0"
	// TiktokFastRerouteTargetMini 是豆包 2.0 Mini（跨平台，480p/720p 可选）。
	TiktokFastRerouteTargetMini = "sd-seedance-2.0mini"
	// TiktokFastRerouteRequestField 是请求级覆盖字段名（读 metadata 内与顶层同名）。
	// 客户端传 {"metadata":{"route_target":"sd-seedance-2.0mini"}} 即逐单生效。
	TiktokFastRerouteRequestField = "route_target"
)

// TiktokFastRerouteTargets 是允许的改派目标集合（写入口与读侧共用一张表）。
//
// 只放**漫屋 ch20 在售**的两个档：不在表里的名字一旦被写进 option，
// 路由层改派过去只会被目标渠道 400，或者落到别的渠道的商品上。
var TiktokFastRerouteTargets = map[string]bool{
	TiktokFastRerouteTargetStandard: true,
	TiktokFastRerouteTargetMini:     true,
}

// NormalizeTiktokFastRerouteTarget 把目标名归一；不在允许集合里返回空串。
func NormalizeTiktokFastRerouteTarget(raw string) string {
	target := trimModelName(raw)
	if TiktokFastRerouteTargets[target] {
		return target
	}
	return ""
}

// IsTiktokFastRerouteSource 判断当前请求是不是本功能管的源商品。
func IsTiktokFastRerouteSource(model string) bool {
	return trimModelName(model) == TiktokFastRerouteSourceModel
}

// TiktokFastRerouteTargetModel 是 option 里配置的默认改派目标，空串 = 未配置。
func TiktokFastRerouteTargetModel() string {
	mu.RLock()
	defer mu.RUnlock()
	return NormalizeTiktokFastRerouteTarget(current.TiktokFastRerouteTarget)
}

// IsTiktokFastRerouteEnabled 判断总开关是否打开。
func IsTiktokFastRerouteEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.TiktokFastRerouteEnabled
}

// ResolveTiktokFastRerouteTarget 返回本次请求应改派到的目标。
//
// 优先级：请求级（逐单）> 后台开关目标 > 空串（不改派）。
// 请求级只在总开关打开时才生效 —— 关掉总开关必须能**一手停掉**整条改派
// （否则客户端一直传 route_target 会让运营无法快速回滚）。
func ResolveTiktokFastRerouteTarget(requested string) string {
	if !IsTiktokFastRerouteEnabled() {
		return ""
	}
	if target := NormalizeTiktokFastRerouteTarget(requested); target != "" {
		return target
	}
	return TiktokFastRerouteTargetModel()
}

// WithTiktokFastReroute 返回「把手动改派开关与目标改成给定值」的策略副本（不落库）。
//
// target 非法时归一成空串；空目标时开关也置 false —— 「开着但没目标」是一个
// 永远不会生效的配置，留在库里只会让后台看着亮着、实际什么也不改派。
func WithTiktokFastReroute(enabled bool, target string) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	normalized := NormalizeTiktokFastRerouteTarget(target)
	out.TiktokFastRerouteTarget = normalized
	out.TiktokFastRerouteEnabled = enabled && normalized != ""
	out.UpdatedAt = nowUnix()
	return out
}

// IsEnabled 判断「规则一（时长）」当前是否生效。
// 三个必要条件缺一不可 —— 与 UpdateFromJSONString 的校验口径保持一致，
// 防止有人绕过 option 分发直接改内存状态。另外还要**不在暂停期内**。
func IsEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return secondsRuleActive(current, nowUnix())
}

// IsRatioRouteEnabled 判断「规则二（比例）」当前是否生效。
//
// 不受 SecondsRulePausedUntil 影响：暂停的是「按时长改派到豆包」这一条，
// 与「按比例改派到 wan3」是两件独立的事。
func IsRatioRouteEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return ratioRuleReady(current)
}

// IsFramesRouteEnabled 判断「规则三（首尾帧）」当前是否生效。
//
// 同样不受 SecondsRulePausedUntil 影响 —— 暂停只针对「按时长改派到豆包」。
// 首尾帧改派是**能力兜底**（源链路根本跑不了首尾帧），不能因为豆包额度用完
// 就跟着停掉，否则带首尾帧的请求会直接 400。
func IsFramesRouteEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return framesRuleReady(current)
}

// IsAnyRouteEnabled 判断是否有**任意一条**规则生效。
//
// 中间件早退必须用这个，不能用 IsEnabled —— 只配了比例/首尾帧规则时
// IsEnabled 是 false，用它会直接跳过整个中间件，那两条规则永远不生效。
//
// 也要考虑按源模型单独配置的规则：公共字段全空、每个源模型各有目标时，
// 只看公共字段会误判成「没有规则生效」，把中间件整个跳过。
func IsAnyRouteEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	// 豆包链路开关关闭本身就是路由依据（规则五必须改派 seedance-2-5 → 班车）：
	// 它不能被其它规则的就绪状态短路掉 —— 否则「开关关了 + 规则五总开关被关」
	// 会让中间件早退，豆包被留在已宣布关闭的链路上静默全挂。
	if doubaoLinkOff(current, nowUnix()) {
		return true
	}
	// 规则八（全量兜底）同样不能被其它规则的就绪状态短路掉：
	// 它是「源链路彻底不可用」时唯一的逃生口，只打开它时规则一~七
	// 全部返回 false，早退会让这个开关静默失效。
	if totalFallbackConfigured(current) {
		return true
	}
	// 规则九（音视频参考改派）同理：它服务的是「源链路物理接不住」的请求
	//（有赞 2026-11-15 切换后标准版仅收参考图），不路由即拒单退款。
	// 只打开它时其它规则全部未配置，早退会让规则九静默失效、拒单复活。
	if refAVCapcutEnabled(current) {
		return true
	}
	// 规则十（seedance-2-5 短时长 → 豆包 Fast）：源模型不在 source_models 里，
	// 上面的循环永远覆盖不到它，必须单独判一次。
	if DoubaoFastShortReadyFor(current, DefaultDoubaoFastSourceModel) {
		return true
	}
	// 促销族自营短档（2026-11-23）：与其它短时长分支同口径 ——
	// 只看公共字段会误判成「没有规则生效」，把中间件整个跳过，
	// 运营会看到「开关打开了但一点反应都没有」。
	if secondsRuleActive(current, nowUnix()) ||
		ratioRuleReady(current) ||
		framesRuleReady(current) ||
		failoverRuleReady(current) {
		return true
	}
	for _, source := range current.allSourceModels() {
		if secondsRuleActiveFor(current, source, nowUnix()) ||
			ratioRuleReadyFor(current, source) ||
			framesRuleReadyFor(current, source) ||
			shortRuleReadyFor(current, source) ||
			// 规则七（电商内容 → CapCut）：勾了总开关就要参与判定。
			// 与上面几条同口径：只看公共字段会误判成「没有规则生效」，
			// 把中间件整个跳过 —— 运营会看到「开关打开了但一点反应都没有」。
			ecommerceReadyFor(current, source) ||
			// 规则六第三分支（CapCut 满血档）：独立于前两条分支，
			// 只打开它时必须单独判一次，否则中间件早退、按钮看起来没反应。
			shortCapcutReadyFor(current, source) ||
			// 规则六第四分支（豆包 Fast）：同理，只开这一个按钮也必须参与判定。
			shortFastReadyFor(current, source) ||
			// 有赞兜底与心笔开关相互独立：只打开有赞按钮时，
			// shortRuleReadyFor 会因 short_link_enabled=false 返回 false，
			// 必须单独判一次，否则中间件早退、按钮看起来没反应。
			shortYouzanReadyFor(current, source) ||
			// 促销族自营短档（2026-11-23）：只开这一个按钮时同样要参与判定。
			promoShortOwnReadyFor(current, source) ||
			// 促销族满血档（2026-11-25）：与自营短档同口径，只开它也必须进场。
			promoShortFullReadyFor(current, source) ||
			// 常驻改派（2026-11-23）不是开关而是按源模型的字段：只要配了
			// promo_resident_model 就必须进场，否则「配了却不生效」且无报错。
			promoResidentConfiguredFor(current, source) {
			return true
		}
	}
	return false
}

// ─────────────────────── 规则五：故障转移 ───────────────────────

// failoverRuleReady 判断规则五是否配全（可以生效）。
//
// 必要条件三个：总开关开着、源模型名非空、目标模型名非空。
// 少任何一个都不生效 —— 与其他规则的「配全才生效」口径一致，
// 避免半开状态下把请求改派成一个空模型名。
func failoverRuleReady(p Policy) bool {
	return p.FailoverEnabled &&
		trimModelName(p.FailoverSourceModel) != "" &&
		trimModelName(p.FailoverTargetModel) != ""
}

// IsFailoverRouteEnabled 判断规则五（故障转移）当前是否生效。
func IsFailoverRouteEnabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return failoverRuleReady(current)
}

// IsFailoverSource 判断模型名是不是规则五的源模型。
func IsFailoverSource(model string) bool {
	mu.RLock()
	defer mu.RUnlock()
	target := trimModelName(model)
	if target == "" {
		return false
	}
	return trimModelName(current.FailoverSourceModel) == target
}

// FailoverTargetModel 返回规则五的目标模型名（备胎）。空 = 未配置。
func FailoverTargetModel() string {
	mu.RLock()
	defer mu.RUnlock()
	return trimModelName(current.FailoverTargetModel)
}

// FailoverSourceModel 返回规则五的源模型名。空 = 未配置。
func FailoverSourceModel() string {
	mu.RLock()
	defer mu.RUnlock()
	return trimModelName(current.FailoverSourceModel)
}

// FailoverUnavailable 判断「源链路当前是否被判定为不可用」。
//
// 两种不可用来源，判定方式不同：
//
//	动态（探针）：FailoverUnavailableUntil > now —— 上游明确回报「额度用完」，
//	              探针置了这个时间戳。额度按天重置，所以到期自动失效。
//	静态（渠道）：源模型在当前分组下**没有启用中的渠道** —— 渠道被 AutoBan
//	              下线或人工关闭。这不需要状态位，查渠道缓存即可，
//	              而且渠道一恢复就自动恢复，不需要任何状态维护。
//
// 中间件要把这两种都算上。只认其中一种的话：渠道真被关了但探针没跑过时，
// 请求会继续撞坏渠道；额度用完但渠道没被下线时，请求会继续白烧预扣。
func FailoverUnavailable(now int64) bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.FailoverUnavailableUntil > now
}

// FailoverReason 返回「源链路不可用」的原因文案（给前端展示）。没有则空串。
func FailoverReason() string {
	mu.RLock()
	defer mu.RUnlock()
	return current.FailoverUnavailableReason
}

// FailoverUnavailableUntil 返回「源链路被判为不可用」的截止时间（Unix 秒）。0 = 未标记。
func FailoverUnavailableUntil() int64 {
	mu.RLock()
	defer mu.RUnlock()
	return current.FailoverUnavailableUntil
}

// FailoverUnavailableSource 返回「谁判定源链路不可用」："auto" / "manual" / ""。
func FailoverUnavailableSource() string {
	mu.RLock()
	defer mu.RUnlock()
	return current.FailoverUnavailableSource
}

// WithFailoverUnavailable 返回「把源链路标记为不可用直到 until」的策略副本（纯函数，不落库）。
//
// until 传 0 表示取消标记（恢复）。
func WithFailoverUnavailable(until int64, reason string) Policy {
	mu.RLock()
	defer mu.RUnlock()
	out := clonePolicy(current)
	out.FailoverUnavailableUntil = until
	out.FailoverUnavailableReason = reason
	if until > 0 {
		out.FailoverUnavailableSource = PauseSourceAuto
		out.UpdatedAt = nowUnix()
	} else {
		out.FailoverUnavailableSource = ""
	}
	return out
}

// WithDoubaoLinkEnabled 返回「把豆包链路开关设成 enabled」的策略副本。
//
// 这是运营唯一的豆包开关语义（一个开关 = 豆包通不通）：
//
//   - 关闭（enabled=false）：DoubaoLinkOffUntil 取下一个北京时间凌晨 2 点
//     （豆包额度重置点，与额度探针同口径）到点自动恢复；同时强制打开规则五
//     总开关 —— 否则 seedance-2-5 会被规则五的开关闸门挡下、改派不了班车。
//   - 开启（enabled=true）：清除截止时间，**并把接单计数归零** ——
//     运营手动打开 = 「我给了一批新额度」，上一轮的额度已经发完，
//     计数不归零的话重新打开后一单都接不到（上限 3、已接 3）。
//
// 两个方向都会清掉旧式**人工**标记与**人工**暂停：开关接管后它们不再是
// 事实源，残留的远期人工标记会在凌晨 2 点把链路重新按死（自动恢复失效）。
// 额度探针写的 auto 标记/自动暂停**保留** —— 人工意图不能覆盖真实额度状态。
//
// ⚠️ 接单上限（DoubaoLinkMaxTasks）**保留**：那是配置项，不是本轮的状态。
// 清掉它等于把「这一批接 3 单」变成「不限」，运营下次打开会突然接单不限量。
func WithDoubaoLinkEnabled(enabled bool) Policy {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	now := nowUnix()
	if enabled {
		out.DoubaoLinkOffUntil = 0
		// 手动重新打开 = 新的一批额度：本轮计数归零。
		out.DoubaoLinkAcceptedTasks = 0
	} else {
		out.DoubaoLinkOffUntil = NextBeijingQuotaReset(now)
		out.FailoverEnabled = true
	}
	if out.FailoverUnavailableSource == PauseSourceManual {
		out.FailoverUnavailableUntil = 0
		out.FailoverUnavailableReason = ""
		out.FailoverUnavailableSource = ""
	}
	if out.PauseSource == PauseSourceManual {
		out.SecondsRulePausedUntil = 0
		out.PauseSource = ""
		out.PauseReason = ""
	}
	out.UpdatedAt = now
	return out
}

// IsDoubaoLinkOff 判断豆包链路开关当前是否处于关闭状态（到点自动恢复）。
func IsDoubaoLinkOff() bool {
	mu.RLock()
	defer mu.RUnlock()
	return doubaoLinkOff(current, nowUnix())
}

// doubaoLinkOff = 「人工关闭且未到点」**或**「接单数达上限」。
//
// 两种关闭都让豆包链路不再接单：请求落备胎班车。
//
// ⚠️ 限额关闭**没有**自动恢复时间：额度是运营手动给的，
// 必须由人再打开一次。到点自愈会把没给的额度又发出去。
func doubaoLinkOff(p Policy, now int64) bool {
	if p.DoubaoLinkOffUntil > now {
		return true
	}
	return doubaoLinkLimitReached(p)
}

// WithManualFailoverUnavailable 返回「人工把源链路标记为不可用直到 until」的策略副本。
//
// 与 WithFailoverUnavailable 的区别只有「来源」：人工标记**不会**被
// 额度探针的成功事件自动解除（探针只解除自己写的 auto 标记）。
//
// 为什么需要人工标记：上游有时不回报「额度用完」这句话，只是直接失败
// （或者失败文案是别的样子，探针认不出来）。这时只能由人点一下按钮
// 把源链路标成不可用，让请求改派到备胎。
func WithManualFailoverUnavailable(until int64, reason string) Policy {
	mu.RLock()
	defer mu.RUnlock()
	out := clonePolicy(current)
	out.FailoverUnavailableUntil = until
	out.FailoverUnavailableReason = reason
	if until > 0 {
		out.FailoverUnavailableSource = PauseSourceManual
		out.UpdatedAt = nowUnix()
	} else {
		out.FailoverUnavailableSource = ""
	}
	return out
}

// WithFailoverEnabled 返回「规则五开关设成 enabled」的策略副本（纯函数，不落库）。
func WithFailoverEnabled(enabled bool) (Policy, error) {
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	if enabled {
		if trimModelName(out.FailoverSourceModel) == "" || trimModelName(out.FailoverTargetModel) == "" {
			return Policy{}, errors.New("failover source model and target model are required")
		}
	}
	out.FailoverEnabled = enabled
	out.UpdatedAt = nowUnix()
	return out, nil
}

// WithFailoverModels 返回「规则五的源/目标模型设成 source/target」的策略副本。
//
// 为什么要单独一个函数：规则五的源与目标是**一对**（谁挂了改派给谁），
// 不像规则一~四那样源与目标分属不同维度。让后台接口分别提交两个字段
// 会出现「只配了源、没配目标」的半开状态 —— 那种状态在中间件里表现为
// 「配了却不生效」，且没有任何报错。
//
// 校验：
//   - 两个模型名都必须非空（Trim 后）；
//   - 两者不能相同 —— 相同就是「改派到自己」，请求会在链路里原地打转。
//
// ⚠️ 这里**不**改 FailoverEnabled：开关是独立的经营决策，配置完模型名
// 不代表运营已经决定启用。是否启用由 WithFailoverEnabled 单独控制。
func WithFailoverModels(sourceModel, targetModel string) (Policy, error) {
	source := trimModelName(sourceModel)
	target := trimModelName(targetModel)
	if source == "" {
		return Policy{}, errors.New("failover source model is required")
	}
	if target == "" {
		return Policy{}, errors.New("failover target model is required")
	}
	if source == target {
		return Policy{}, errors.New("failover source and target model must differ")
	}
	mu.RLock()
	out := clonePolicy(current)
	mu.RUnlock()
	out.FailoverSourceModel = source
	out.FailoverTargetModel = target
	out.UpdatedAt = nowUnix()
	return out, nil
}

// FailoverConfigured 判断规则五的源与目标是否都配好了（不要求开关开着）。
//
// 用途：后台接口要区分「还没配过规则五」与「配了但开关关着」——
// 前者要提示先配模型名，后者只提示可以打开开关。两者都返回 false 的话，
// 运营永远不知道自己缺哪一步。
func FailoverConfigured() bool {
	mu.RLock()
	defer mu.RUnlock()
	return trimModelName(current.FailoverSourceModel) != "" &&
		trimModelName(current.FailoverTargetModel) != ""
}

// IsSecondsRuleEnabledFor 判断「规则一（时长）对某个源模型是否生效」。
//
// 与 IsEnabled 的区别：目标模型名按**源模型**取，并且叠加该源模型的专属开关
// （source_overrides[模型].seconds_rule_enabled）。所以规则一对两个源模型
// 可以一个开、一个关 —— 这正是「只停活动版改派豆包、母本照旧」的实现方式。
//
// 全局暂停（SecondsRulePausedUntil）仍然优先：豆包真没额度时，
// 单独开启某个源模型并不能让它跑起来，所以暂停期内一律不生效。
func IsSecondsRuleEnabledFor(sourceModel string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return secondsRuleActiveFor(current, sourceModel, nowUnix())
}

// IsRatioRouteEnabledFor 判断「规则二（比例）对某个源模型是否生效」。
// 目标模型名按源模型取。
func IsRatioRouteEnabledFor(sourceModel string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return ratioRuleReadyFor(current, sourceModel)
}

// IsFailoverAfterDoubaoEnabledFor 判断「该源模型被规则一改派到豆包后，
// 是否允许继续降级到班车」。默认开启（三态指针 nil）。
//
// ⚠️ 只用于规则一改派之后的第二段降级（tryFailoverAfterDoubaoRoute），
// 不用于规则五的顶层判定 —— 客户直接请求 seedance-2-5 时仍按公共配置降级。
func IsFailoverAfterDoubaoEnabledFor(sourceModel string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return current.failoverAfterDoubaoEnabledFor(sourceModel)
}

// IsFramesRouteEnabledFor 判断「规则三（首尾帧）对某个源模型是否生效」。
// 目标模型名按源模型取。
func IsFramesRouteEnabledFor(sourceModel string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return framesRuleReadyFor(current, sourceModel)
}

// IsSecondsRulePaused 报告规则一当前是否处于暂停期。
func IsSecondsRulePaused() bool {
	mu.RLock()
	defer mu.RUnlock()
	return secondsRulePaused(current, nowUnix())
}

// SecondsRulePausedUntil 返回规则一的暂停截止时间（Unix 秒），0 表示未暂停。
//
// ⚠️ 返回的是**配置值**，不是「是否生效」—— 已过期的截止时间同样会原样返回。
// 判断是否生效请用 IsSecondsRulePaused。
func SecondsRulePausedUntil() int64 {
	mu.RLock()
	defer mu.RUnlock()
	return current.SecondsRulePausedUntil
}

func secondsRuleReady(p Policy) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.TargetModel != "" &&
		p.TriggerSeconds > 0
}

// secondsRuleReadyFor 判断「规则一对某个具体源模型是否配全」。
//
// 与 secondsRuleReady 的区别：目标模型名按**源模型**取
// （公共值或该源模型的专属覆盖）。
//
// 为什么需要单独一份：活动版专属覆盖了 TargetModel 时，
// 公共 TargetModel 可能仍指向豆包 —— 那样两个源模型都改派豆包、各自配全，
// 但共用一条校验口径会误判「都没配全」而把路由关掉。
// secondsRuleReadyFor 判断「规则一对某个具体源模型是否配全且未被单独关掉」。
//
// 与 secondsRuleConfiguredFor 的区别：**这里叠加了该源模型的专属开关**。
// 开关是「要不要改派」的经营决策，不影响「这条规则配没配全」——
// 后者决定整份策略算不算数（见 anyRuleReady）。
func secondsRuleReadyFor(p Policy, sourceModel string) bool {
	return secondsRuleConfiguredFor(p, sourceModel) && p.secondsRuleEnabledFor(sourceModel)
}

// secondsRuleConfiguredFor 判断「规则一对某个源模型是否配全」（不看开关）。
//
// 为什么需要单独一份：anyRuleReady 用它判断「整份策略配全了没有」。
// 若那里也看开关，两个模型的改派都被关掉时会把 Enabled 判成 false ——
// 首尾帧规则会跟着一起停，带首尾帧的请求将 100% 400，而且没有任何报错。
func secondsRuleConfiguredFor(p Policy, sourceModel string) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.TargetModelFor(sourceModel) != "" &&
		p.TriggerSeconds > 0
}

// SecondsTriggerSecondsFor 返回规则一对该源模型的**时长下界**（秒）。
//
// 0 = 不设下界（2026-11-20 口径：不带参考音视频就改派）；
// 非 0 = 只有「秒数 > 该值」才改派（2026-11-23 老板口径：特惠 >15 秒）。
//
// 为什么按源模型而不走公共 TriggerSeconds：活动版（按次 ¥4.5/次）依赖
// 「不看时长、全部改派」的旧口径，给它加下界会把 30 秒的按次单留在源链路。
func (p Policy) SecondsTriggerSecondsFor(sourceModel string) int {
	if override, ok := p.overrideFor(sourceModel); ok && override.SecondsTriggerSeconds > 0 {
		return override.SecondsTriggerSeconds
	}
	return 0
}

// hasSourceModel 判断策略是否配了**至少一个**源模型。
//
// 单值字段（SourceModel）与多值字段（SourceModels）任一非空即算配了 ——
// 只配 source_models 的新式配置不能被判定成「没配全」，否则路由会被静默关掉。
func (p Policy) hasSourceModel() bool {
	if strings.TrimSpace(p.SourceModel) != "" {
		return true
	}
	for _, name := range p.SourceModels {
		if strings.TrimSpace(name) != "" {
			return true
		}
	}
	return false
}

// IsSourceModel 判断「这个模型名是不是本策略的源模型」。
//
// 判定口径 = SourceModel（单值）与 SourceModels（多值）的**并集**。
//
// 为什么两者都留着：生产的 options 里存的是单值格式（"source_model"），
// 它必须继续生效；而多源场景（seedance2.5 促销族）需要数组形式。
// 两个字段都配时取并集 —— 不能是「后者覆盖前者」，那样改配置的人
// 会发现原来的单源突然不生效了。
//
// ⚠️ 两边都容忍首尾空格：生产上真出现过「 seedance2.5-特惠」这种请求
// （model/log.go 里记着同一个事故）。请求侧与配置侧都要 Trim。
func (p Policy) IsSourceModel(model string) bool {
	target := trimModelName(model)
	if target == "" {
		return false
	}
	if trimModelName(p.SourceModel) == target {
		return true
	}
	for _, name := range p.SourceModels {
		if trimModelName(name) == target {
			return true
		}
	}
	return false
}

// TargetModelFor 返回「规则一对某个源模型生效的目标模型名」。
//
// 优先级：源模型专属覆盖 > 公共 TargetModel。
// 为什么要按源模型区分：促销族的两个成员可以各自配兜底链路
// （例如母本 → 豆包按次、活动版 → 另一条按次链路），只改公共字段会同时改到两个。
//
// ⚠️ 这里的返回值**只对源模型有效**：非源模型返回空串，
// 调用方不应拿它去改派请求。
func (p Policy) TargetModelFor(sourceModel string) string {
	if override := p.targetFor(sourceModel, fieldTarget); override != "" {
		return override
	}
	return p.TargetModel
}

// RatioTargetModelFor 返回「规则二（比例）对某个源模型生效的目标模型名」。
// 优先级同 TargetModelFor。
func (p Policy) RatioTargetModelFor(sourceModel string) string {
	if override := p.targetFor(sourceModel, fieldRatio); override != "" {
		return override
	}
	return p.RatioTargetModel
}

// FramesTargetModelFor 返回「规则三（首尾帧）对某个源模型生效的目标模型名」。
// 优先级同 TargetModelFor。
func (p Policy) FramesTargetModelFor(sourceModel string) string {
	if override := p.targetFor(sourceModel, fieldFrames); override != "" {
		return override
	}
	return p.FramesTargetModel
}

// ShortTargetModelFor 返回「规则六（短时长分流）对某个源模型生效的目标模型名」。
// 优先级同 TargetModelFor。
func (p Policy) ShortTargetModelFor(sourceModel string) string {
	if override := p.targetFor(sourceModel, fieldShort); override != "" {
		return override
	}
	return p.ShortTargetModel
}

// IsShortRouteEnabledFor 判断「规则六（短时长分流）对某个源模型是否生效」。
//
// 与 IsSecondsRuleEnabledFor 同一口径：目标模型按源模型取，叠加该源模型的
// 专属开关（source_overrides[模型].short_rule_enabled）。
//
// 不受 SecondsRulePausedUntil 影响 —— 暂停的是「改派到豆包」那一条，
// 与「短任务换到同渠道标准档」是两件独立的事。
func IsShortRouteEnabledFor(sourceModel string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return shortRuleReadyFor(current, sourceModel)
}

// shortRuleReadyFor 判断「规则六对某个具体源模型是否配全**且未被关掉**」。
//
// 两层闸门：全局链路开关（short_link_enabled）与按源模型开关
// （source_overrides[模型].short_rule_enabled），任何一层关掉都不生效。
func shortRuleReadyFor(p Policy, sourceModel string) bool {
	return shortRuleConfiguredFor(p, sourceModel) &&
		p.shortLinkEnabledFor() &&
		p.shortRuleEnabledFor(sourceModel)
}

// shortRuleConfiguredFor 判断「规则六对某个源模型是否配全」（不看开关）。
//
// 与 ratioRuleConfiguredFor 的分工完全对齐：configured 那一份供 anyRuleReady
// 判断「整份策略算不算数」，叠加开关的 ready 那一份决定「要不要真的改派」。
//
// 少一个条件：规则六**没有独立的触发值必填**（阈值缺省 10 秒），
// 所以只要目标模型名非空就算配全。
func shortRuleConfiguredFor(p Policy, sourceModel string) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.ShortTargetModelFor(sourceModel) != ""
}

// secondsRulePaused 判断当前是否处于规则一的暂停期。
//
// 用 `>` 而不是 `>=`：截止时间那一秒**已经恢复**。
// 例：截止 1793404800，在 now=1793404800 时返回 false（不再暂停）。
func secondsRulePaused(p Policy, now int64) bool {
	return p.SecondsRulePausedUntil > now
}

// secondsRuleActive = 配全了 且 不在暂停期 且 豆包链路开着。
func secondsRuleActive(p Policy, now int64) bool {
	return secondsRuleReady(p) && !secondsRulePaused(p, now) && !doubaoLinkOff(p, now)
}

// secondsRuleActiveFor = 对某个源模型配全了 且 不在暂停期 且 豆包链路开着。
func secondsRuleActiveFor(p Policy, sourceModel string, now int64) bool {
	return secondsRuleReadyFor(p, sourceModel) && !secondsRulePaused(p, now) && !doubaoLinkOff(p, now)
}

// nowUnix 是当前时间的 Unix 秒。
//
// 声明成变量而不是直接调 time.Now()，**只为单测可替换** ——
// 测「到期自动恢复」不可能真的等一天。生产代码路径永远走默认实现。
var nowUnix = func() int64 { return time.Now().Unix() }

func ratioRuleReady(p Policy) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.RatioTargetModel != "" &&
		p.TriggerRatio != ""
}

// ratioRuleReadyFor 判断「规则二对某个具体源模型是否配全**且未被单独关掉**」。
// 目标模型名按源模型取（公共值或该源模型的专属覆盖）。
//
// 与 ratioRuleConfiguredFor 的分工完全对齐 secondsRuleReadyFor / secondsRuleConfiguredFor：
// **这里叠加该源模型的专属开关**（source_overrides[模型].ratio_rule_enabled），
// 开关决定「要不要改派」；「配没配全」由 configured 那一份供 anyRuleReady 使用。
func ratioRuleReadyFor(p Policy, sourceModel string) bool {
	return ratioRuleConfiguredFor(p, sourceModel) && p.ratioRuleEnabledFor(sourceModel)
}

// ratioRuleConfiguredFor 判断「规则二对某个源模型是否配全」（不看开关）。
//
// 为什么需要单独一份：anyRuleReady 用它判断「整份策略配全了没有」。
// 若那里也看开关，两个源模型的比例改派都被关掉时会把 Enabled 判成 false ——
// 配置的语义只是「先别改派」，不是「这份配置作废」；
// 将来重新打开开关时路由已经死了，而且没有任何报错。
func ratioRuleConfiguredFor(p Policy, sourceModel string) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.RatioTargetModelFor(sourceModel) != "" &&
		p.TriggerRatio != ""
}

// framesRuleReady 判断规则三是否配全。
//
// 比另外两条少一个条件：**没有「触发值」可配**。首尾帧是能力约束，
// 请求里出现 first_frame/last_frame 就命中，不存在阈值。
func framesRuleReady(p Policy) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.FramesTargetModel != ""
}

// framesRuleReadyFor 判断「规则三对某个具体源模型是否配全」。
// 目标模型名按源模型取（公共值或该源模型的专属覆盖）。
func framesRuleReadyFor(p Policy, sourceModel string) bool {
	return p.Enabled &&
		p.hasSourceModel() &&
		p.framesRuleEnabledFor(sourceModel) &&
		p.FramesTargetModelFor(sourceModel) != ""
}

// framesRuleEnabledFor 判断该源模型的规则三是否被单独关掉。默认 = 开启。
//
// 与 secondsRuleEnabledFor 同口径（三态指针）：没写这个字段时保持
// 「改版前行为逐字节不变」，显式 false 才停这个源模型。
func (p Policy) framesRuleEnabledFor(sourceModel string) bool {
	override, ok := p.overrideFor(sourceModel)
	if !ok || override.FramesRuleEnabled == nil {
		return true
	}
	return *override.FramesRuleEnabled
}

// refAVRuleEnabledFor 判断该源模型的规则九是否被单独关掉。默认 = 开启。
func (p Policy) refAVRuleEnabledFor(sourceModel string) bool {
	override, ok := p.overrideFor(sourceModel)
	if !ok || override.RefAVRuleEnabled == nil {
		return true
	}
	return *override.RefAVRuleEnabled
}

func clonePolicy(p Policy) Policy {
	out := p
	// ShortLinkEnabled 是全局开关指针：浅拷贝会让 Get() 返回的副本与全局状态
	// 共享同一个 bool，调用方一改就悄悄改到了全局配置（与 SourceOverrides
	// 里的指针同一类问题）。
	if p.ShortLinkEnabled != nil {
		enabled := *p.ShortLinkEnabled
		out.ShortLinkEnabled = &enabled
	}
	// Wan3RefVideoHkEnabled 同理（三态指针，nil 表示「未配 = 默认开启」）。
	if p.Wan3RefVideoHkEnabled != nil {
		enabled := *p.Wan3RefVideoHkEnabled
		out.Wan3RefVideoHkEnabled = &enabled
	}
	// EcommercePromptKeywords 是切片：浅拷贝会让 Get() 返回的副本与全局状态
	// 共享底层数组，调用方改一个元素就悄悄改到了全局配置。
	if p.EcommercePromptKeywords != nil {
		out.EcommercePromptKeywords = append([]string(nil), p.EcommercePromptKeywords...)
	}
	// SourceOverrides 是 map：浅拷贝会让 Get() 返回的副本与全局状态共享底层 map，
	// 调用方改一个键就悄悄改到了全局配置。必须深拷贝。
	if p.SourceOverrides != nil {
		out.SourceOverrides = make(map[string]SourceOverride, len(p.SourceOverrides))
		for key, value := range p.SourceOverrides {
			// SecondsRuleEnabled / RatioRuleEnabled 是指针：浅拷贝会让副本与全局状态
			// 共享同一个 bool，调用方一改就悄悄改到了全局配置（与 map 浅拷贝同一类问题）。
			if value.SecondsRuleEnabled != nil {
				enabled := *value.SecondsRuleEnabled
				value.SecondsRuleEnabled = &enabled
			}
			if value.RatioRuleEnabled != nil {
				enabled := *value.RatioRuleEnabled
				value.RatioRuleEnabled = &enabled
			}
			if value.FailoverAfterDoubaoEnabled != nil {
				enabled := *value.FailoverAfterDoubaoEnabled
				value.FailoverAfterDoubaoEnabled = &enabled
			}
			if value.ShortRuleEnabled != nil {
				enabled := *value.ShortRuleEnabled
				value.ShortRuleEnabled = &enabled
			}
			if value.EcommerceRuleEnabled != nil {
				enabled := *value.EcommerceRuleEnabled
				value.EcommerceRuleEnabled = &enabled
			}
			if value.FramesRuleEnabled != nil {
				enabled := *value.FramesRuleEnabled
				value.FramesRuleEnabled = &enabled
			}
			if value.RefAVRuleEnabled != nil {
				enabled := *value.RefAVRuleEnabled
				value.RefAVRuleEnabled = &enabled
			}
			if value.PromoShortOwnEnabled != nil {
				enabled := *value.PromoShortOwnEnabled
				value.PromoShortOwnEnabled = &enabled
			}
			if value.PromoShortFullEnabled != nil {
				enabled := *value.PromoShortFullEnabled
				value.PromoShortFullEnabled = &enabled
			}
			out.SourceOverrides[key] = value
		}
	}
	return out
}
