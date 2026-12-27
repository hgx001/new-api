package model

import (
	"regexp"
	"sort"
	"strings"
)

// upstreamAliasModels 列出「对外用别名售卖、上游却另有其模型/供应商」的对外模型名。
//
// 为什么只针对这几个模型：这类模型对外展示的是别名（例如 seedance2.5-特惠），
// 一旦任何下游可见的字段里出现上游或供应商的字样（wan3 / aliyun / 有赞 …），
// 用户就能直接反推出真实货源，别名就白起了。其它模型本来就是原样对外，
// 遮它们的字样只会让报错更难读，还可能把用户自己买的东西的名字也打散。
//
// ⚠️ 这是所有脱敏逻辑的**总开关**：IsUpstreamAliasModel 返回 false 时，
// RedactUpstreamIdentity 与 redactAliasTaskUpstream 都直接 return —— 不报错、
// 不告警，上游模型名和上游回执原样漏给下游。所以从这里删一行等于关掉一条防线的开关。
// 改动前先看 model/channel_hide_guard_test.go 与
// relay/seedance25_tehui_channel_hide_test.go，那里锁住了这份名单。
var upstreamAliasModels = map[string]bool{
	// 上游是渠道 17「有赞 Wan3」(type 63) 的 wan3.0-video-prime（2026-10-29 起）。
	// 生产 abilities 表里这个别名与 wan3.0-video-prime 同挂渠道 17。
	"seedance2.5-特惠": true,
	"seedance2.5特惠版": true, // 同一模型的历史旧名
	// seedance2.5-活动（2026-11-02 加）：seedance2.5 促销族的**按次档**，
	// 与母本 seedance2.5-特惠 是同一个商品的两种售价形态。
	//
	// ⚠️ 2026-11-03 起上游**变了**：活动版的常驻链路从渠道 17「有赞 Wan3」的
	// wan3.0-video-prime 换成渠道 25「心笔 Model Router」的 wan3.0-video
	// （兜底路由才走豆包 seedance-2-5）。
	//
	// ⚠️ 必须与母本享受**完全相同**的保护级别：漏了它，
	// redactAliasTaskUpstream 会直接 return —— 上游回执（任务号 + 成本 +
	// 原片直链）原样进对外 DTO。而这是促销档，下单的人最多、最需要藏货源。
	//
	// ⚠️ 走心笔链路的额外风险：成片还要经交付处理才对外，出口里一旦带出
	// **未经交付处理的 480P 源片直链**，用户既能看穿货源、也能绕过本站拿走源片。
	"seedance2.5-活动": true,
	// 两跳链路（2026-10-30 加）：上游是 wan3.0-video 的 480P 原片。
	//
	// 为什么它比别的模型更该脱敏：出口 2 的 data 字段里挂着**上游 OSS 签名直链**
	// （带 OSSAccessKeyId + Signature，24 小时内有效），而那条直链指向的是
	// **还没做提升的 480P 原片** —— 用户能绕过本站直接下载到没提升的成片，
	// 商业逻辑直接被击穿。遮掉它是「交付正确性」问题，不只是「藏货源」问题。
	//
	// ⚠️ 新旧两个名字**都要在名单里**（旧名 2026-10-30 改名前的公开名，
	// 过渡期保留可调用）。漏了旧名 → 旧名调用方的 data 字段仍会漏出上游直链。
	"wan3.0-720p-特惠": true,
	"wan3.0-720p-官网": true,
	// 按次档（2026-11-01 加）：上游是心笔 Model Router 的 wan3.0-video 源片，
	// 成片还要走交付处理才对外。与特惠同一套风险：出口里一旦带出上游模型名或
	// **未经交付处理的源片直链**，用户既能看穿货源、也能绕过本站拿走源片。
	"wan3.0-720p-按次": true,
	// wan3.0-班车（2026-11-04 加，原名「wan3.0-排队」）：上游是「视频生成车站」
	// 排队通道的万相 wan3，底层是攒批发车的车队模式。
	//
	// 为什么必须脱敏：对外名「wan3.0-班车」里的 wan3 就是上游模型名本身，
	// 而上游回执（task.Data）里还有上游任务号 T130、上游成片直链域名与路径。
	// 不脱敏的话，用户一眼就能反推货源是万相，也能直接看到车站在上游的目录结构。
	//
	// ⚠️ 另有「交付正确性」风险：上游直链只有约 24 小时有效，本站已把成片
	// 转存到 COS；若脱敏失效导致 data 字段漏出上游直链，用户会绕过本站
	// 直接去抓那条**会过期的**地址，过期后拿到的是一个打不开的链接，
	// 却以为是自己拿到了成片。
	//
	// ⚠️ 旧名「wan3.0-排队」**故意不在名单里**：改名时生产库尚无该模型的
	// 渠道与能力记录，不存在旧名调用方，留着只会让脱敏范围无谓扩大。
	// 万一将来要恢复旧名，必须同时把这一行补回来。
	"wan3.0-班车": true,
}

// upstreamNeutralWord 是替换后的中性词：既点明"来自上游"，又不暴露是谁。
const upstreamNeutralWord = "上游"

// upstreamVendorLiterals 是**渠道 / 供应商身份词**：所有模型都要替换成「上游」。
//
// 口径（2026-10-30 老板定）：有渠道的，直接说成「上游」就行。
// 这类词出现就等于点名了货源（"youzan wan3 rejected the request"、
// "model aliyun:wan-3.0 does not support"），跟客户买的是哪个模型无关 ——
// 客户调 gpt-4o 时上游报 aliyun 的错误，照样不该让他看见。
var upstreamVendorLiterals = []string{
	// 阿里 / 万相
	"阿里云", "阿里", "万相", "aliyun",
	// 其它上游供应商
	"腾讯云", "腾讯", "tencent cloud", "tencent",
	"有赞", "youzan",
	"豆包", "doubao",
	"火山", "volcengine",
	"dashscope", "百炼",
	"漫屋", "manwu", "arcreel",
	"三元", "巡狩",
	"二春", "erchun",
	"youkou",
	"sensenova", "商汤",
	"megabyai", "megaai",
	// SeetaCloud PRISM 链的**上游工作流 ID**（2026-12-27 对外改名 minimax_h3）：
	// 上游报错可能点名 minimax_h3_prism，客户买的是 minimax_h3，
	// 这个名字会暴露「你调 A、实际跑 B」及网关内部工作流身份，一律摘成「上游」。
	"minimax_h3_prism",
	"dola",
	"gpt-pool", "sub2api", "coding plan",
	"autodl",
	// CapCut（剪映国际版，2026-11-15 加）：Worker 侧平台 id 就是 "capcut"，
	// 上游报错文案直接点名它（"capcut 远端暂不支持参考音频，任务未提交"）。
	// 这个字样出现在客户可见的退款日志 reason 里，等于告诉客户
	// 「你的单被改派到了剪映国际版的某个档位」——而对客户公开售卖的
	// 是 cp-seedance-* 这类档位名，平台名属于渠道证据，必须遮。
	//
	// ⚠️ 「剪映」要一起遮：Worker 的中文文案里写的是「剪映」而不是 capcut，
	// 只遮英文名会留下中文这一半。
	//
	// ⚠️ 必须放**全局**供应商词表（对所有模型生效）：报错文案来自上游，
	// 跟客户买的是哪个模型无关 —— 客户调 gpt-4o 时上游报 capcut 的错，
	// 照样不该让他看见。
	"capcut", "剪映",
	// 视频生成车站（2026-11-04 加）：上游站点域名与品牌词。
	// 出现在上游回执/报错里的这些字样等于直接报出货源。
	"视频生成车站", "yuanmengstudio", "yuanmeng",
	// SeetaCloud（2026-11-06 加）：自建实例的域名与品牌词。
	// 上游报错与回执里出现这些字样等于直接报出货源。
	//
	// ⚠️ 只放 "seetacloud" 这个完整词。裸 "seeta" 会被当成子串误伤
	// 其它正常英文词（字面量匹配没有词边界），所以短词走下面的 patterns。
	"seetacloud",
	// 客美 Kemeitv（2026-11-19 加）：上游站点域名与品牌词。
	// 上游报错与回执里出现这些字样等于直接报出货源。
	//
	// ⚠️ 2026-11-23 补齐三种写法：上游文案既有英文 kemeitv，也有裸词 kemei，
	// 还有中文「客美」（渠道名就叫「客美 Kemeitv」）。只收完整英文名会留下
	// 中文与裸词这一半，等于没遮。裸 "keme" 仍不放（会误伤其它英文词）。
	"kemeitv", "kemei", "客美",
	// 米粒 API（2026-12-03 加）：上游站点域名与品牌词。
	//
	// 与其它供应商同口径：上游报错文案、回执里的品牌词出现在客户可见的
	// 日志/退款原因里等于直接报出货源。渠道名就叫「米粒 API」，中文也要遮。
	"miliapi", "米粒",
	// HooksAI（2026-11-22 加）：有赞渠道的下游分销商品牌词。
	//
	// 生产实测（new logs.id=15168/15169，model=seedance2.5-特惠，渠道 17）：
	//   "HooksAI 的 Seedance 2.5 Flash 不支持视频参考，请移除参考视频后提交"
	// 它把「你的单被转给了谁」直接写在文案里 —— 客户拿到就能去搜这个分销商，
	// 于是本站在上游链路里就透明了。属渠道证据，按既有口径换成「上游」。
	//
	// ⚠️ 与其它供应商词一样放**全局**表：客户调任何模型都可能被转到这里。
	"hooksai",
}

// upstreamModelLiterals 是**上游模型名**：对**所有模型**替换成「上游」。
//
// 口径变更（2026-11-23 老板定）：模型名（wan3 / wan-3.0 / mw-sd2.5 …）本身就是
// 货源证据，不论客户买的是不是别名模型，对客文案里都不许出现。之前只对别名
// 模型生效，结果客美链路（非别名）的报错照样点名 wan3.0-video-tj。
//
// 顺序敏感：长词必须排在前面，保证 "wan3.0-video-prime-1080p" 这类组合词
// 被整体替换，而不是先命中短词、留下 "上游-prime-1080p" 这种碎片。
var upstreamModelLiterals = []string{
	// 客美档位全名（2026-11-23 加）：先整体命中，避免被 "wan3.0-video" 削成
	// "上游-tj" / "上游-prime-tj" 这种还能看出档位的碎片。
	"wan3.0-video-prime-tj",
	"wan3.0-video-tj",
	"hk-wan3",
	// 妙物（mw）系列（2026-11-20 加）：促销族母本的常驻上游换成
	// mw-sd2.5-flash 后，它只作为**内部执行模型**存在 —— 对客仍是
	// seedance2.5-特惠。上游报错/回执里一旦出现这个名字，等于把
	// 「你调 A、实际跑 B」直接告诉客户，货源也就暴露了。
	//
	// 长词在前：mw-sd2.5-flash 必须先整体命中，否则会留下
	// 「上游-flash」这种碎片。
	"mw-sd2.5-flash",
	"mw-sd2.5",
	// 组合写法（供应商部分由 upstreamVendorLiterals 负责）
	"aliyun:wan-3.0",
	"aliyun:wan3.0",
	"aliyun wan3",
	// wan3 系列：我们对外卖的 wan3.0-* 变体 + 上游的 wan-3.0
	"wan3.0-video-prime-1080p",
	"wan3.0-1080p-慢速",
	"wan3.0-video-官网",
	"wan3.0-video-prime",
	"wan3.0-video-smart",
	"wan3.0-video-480p",
	"wan3.0-smart",
	"wan3.0-480p",
	"wan3-新大陆",
	"wan3.0-video",
	"wan3.0",
	"wan-3.0",
	"wan3",
	// 条件路由的目标模型名（2026-10-30 加）。
	//
	// seedance-2-5 本身是我们公开售卖的模型，不暴露货源；但它出现在
	// seedance2.5-特惠 的报错文案里，等于把「你调 A、实际跑 B」的改派
	// 结果告诉客户（规则一：30 秒 → seedance-2-5）。
	"seedance-2-5",
}

// upstreamVendorPatterns 是字面量覆盖不到的供应商写法。
var upstreamVendorPatterns = []*regexp.Regexp{
	// 独立的 "ali"：不能裸匹配，否则 validate / invalid 会被误伤
	regexp.MustCompile(`(?i)\bali\b`),
	// LK888 这类渠道编号
	regexp.MustCompile(`(?i)\bLK[0-9]+\b`),
	// SeetaCloud 的短品牌词：必须带词边界，否则 "seeta" 会误伤正常英文词
	regexp.MustCompile(`(?i)\bseeta\b`),
	// ArcReel-H3 上游内部工作流 ID（2026-11-08 真机验证）：上游 400 文案会点名
	// 「纯文生视频请用 minimax_h3_lightx2v_no_pic」「需要多参考档
	// minimax_h3_lightx2v_v5_15s」。这些是上游 ComfyUI 工作流 ID，不是客户买的
	// 任何对外模型，出现在对客响应/日志里等于把上游实现细节一起交出去。
	//
	// ⚠️ 必须放在**全局**供应商词表：upstreamModelLiterals 只对
	// upstreamAliasModels 生效，而 minimax_h3_omni 不是别名模型，放那里等于没加。
	// 同时不能遮 minimax_h3_omni / minimax_h3_v2 —— 那是客户自己买的模型名，
	// 报错里留着才看得懂。
	regexp.MustCompile(`(?i)\bminimax_h3_lightx2v[a-z0-9_]*`),
}

// upstreamModelPatterns 是字面量覆盖不到的上游模型名写法。
var upstreamModelPatterns = []*regexp.Regexp{
	// wan3 / wan 3 / wan-3 的其它写法
	regexp.MustCompile(`(?i)\bwan[\s\-_]?3(\.0)?\b`),
}

// upstreamTierWordPatterns 处理上游**档位名** prime（wan3.0-video-prime 的尾缀）。
//
// 2026-11-12 生产实测（logs.id=14649，渠道 17，seedance2.5-特惠）：上游 400
// 用两种写法点名档位，而 upstreamModelLiterals 只收了完整模型名，两种都漏：
//
//	{"code":"PRIME_DURATION_TOO_SHORT"}          ← 错误码前缀
//	"由于服务器保护机制，暂时不受理低于 10 秒以下的prime任务"  ← 中文里的裸词
//
// 为什么是「删除」而不是像别的身份词那样换成「上游」：换成中性词会得到
// "上游_DURATION_TOO_SHORT"（错误码被改坏）和「不受理低于 10 秒以下的上游任务」
// （读不通）。删掉档位名后 code 仍是机器可读的 DURATION_TOO_SHORT，文案也顺。
//
// 两条规则必须分开：\bprime\b 在 "PRIME_DURATION..." 里**匹配不到**（下划线是
// 单词字符，e 后面不构成词边界），只靠裸词规则会漏掉整条错误码。
//
// ⚠️ 词边界不能去掉："primary" / "primer" / "primeval" 里 prime 只是子串，
// 裸匹配会把它们削成 "ry" / "r" / "val"。
//
// ⚠️ 只对别名模型生效、且必须在 redactWithTokens **之后**跑：先让完整模型名
// wan3.0-video-prime 被整体替换成「上游」，否则这里会把它削成
// "wan3.0-video-"、最终留下 "上游-" 碎片。生产 abilities 表里
// wan3.0-video-prime 也对外可见，客户直接买它时 prime 是他自己的模型名，
// 不该被删 —— 所以绝不能放进 upstreamVendorLiterals（那份全局生效）。
var (
	upstreamTierCodePrefixPattern = regexp.MustCompile(`(?i)\bprime_`)
	upstreamTierBareWordPattern   = regexp.MustCompile(`(?i)\bprime\b[ \t]*`)
	redundantSpacesPattern        = regexp.MustCompile(`[ \t]{2,}`)
)

// upstreamFlashNumberedPattern / upstreamFlashBarePattern 处理上游**档位名** flash。
//
// 2026-11-22 生产实测（new logs.id=15168/15169，渠道 17，model=seedance2.5-特惠，
// 客户带了参考视频）：
//
//	"HooksAI 的 Seedance 2.5 Flash 不支持视频参考，请移除参考视频后提交"
//
// 客户买的是 seedance2.5-特惠（对外名里没有 flash），文案却点名 Flash ——
// 等于告诉客户「你调 A、实际跑的是 Flash」。与 prime 同理，这属于**档位名泄漏**，
// 要在出口层摘掉。
//
// 为什么不像 prime 那样只对别名模型生效：flash 档位在**非别名**模型上也会漏
// （客户买 seedance-2-5 被改派、买 el-seedance-2.5 时上游报 Flash）。
// 所以判据改成「客户买的模型名里本身有没有 flash」：
//   - 客户买的就是 flash 档（cp-seedance-2.5flash / el-gemini-1.2flash /
//     Seedream 5.0 Flash）→ 原样保留，那是他自己买的东西的名字；
//   - 客户买的不是 flash 档 → 摘掉，避免暴露真实执行的档位。
//
// 两条正则分工：带版本的写法（"Seedance 2.5 Flash" / "2.6flash" /
// "seedance-2.6-flash-m3"）只摘 flash、保留版本号；剩下的裸词（"Seedance Flash"）直接删。
//
// ⚠️ 2026-12-19 起因 Seedance 2.6 档（对外 seedance-2.6-m3、上游
// seedance-2.6-flash-m3）把「带数字的写法」从写死 2.5 放宽到 2.x：
// 上游报错会点名 `2.6flash` 这种**连写**形态，裸词规则匹配不到
// （'6' 与 'f' 都是单词字符，没有词边界），之前的 2.5 模式也漏。
// 捕获组把版本号原样带回（不能用固定 "2.5"，否则 2.6 会被改写成 2.5）。
//
// ⚠️ 裸词规则刻意**不加前置词边界**（\bflash 匹配不到 "2.5flash"，因为 5 和 f
// 都是单词字符），只有后置 \b，所以 "flashy" / "flashback" 不会被削。
var (
	upstreamFlashNumberedPattern = regexp.MustCompile(`(?i)(2(?:\.?[0-9]+)+)[\s._\-]*flash\b`)
	upstreamFlashBarePattern     = regexp.MustCompile(`(?i)[\s._\-]*\bflash\b`)
)

// redactUpstreamFlashWord 把上游档位名 flash 从对客文案里摘掉。
// 客户买的模型名里本身带 flash 时原样返回（见 upstreamFlashNumberedPattern 注释）。
func redactUpstreamFlashWord(text string, modelName string) string {
	if text == "" || strings.Contains(strings.ToLower(modelName), "flash") {
		return text
	}
	text = upstreamFlashNumberedPattern.ReplaceAllString(text, "${1}")
	text = upstreamFlashBarePattern.ReplaceAllString(text, "")
	return redundantSpacesPattern.ReplaceAllString(text, " ")
}

// RedactUserLogFlash 把客户可见日志里的档位名 flash **一律**摘掉，不豁免任何模型。
//
// 与 RedactUpstreamText 内部那次 flash 过滤的区别：那里客户买的模型名本身含
// flash（Seedream 5.0 Flash / cp-seedance-2.5flash）时原样保留，因为那是**即时
// 接口文案** —— 客户看到自己刚买的名字被改，会以为系统偷偷换了模型。
//
// 日志出口的判据不同（2026-12-05 老板口径）：日志是事后的、可导出可截图的记录，
// 只要出现 flash 就等于把「对外名 A、实际跑 flash」这条内部链路写死了。所以日志
// 里不保留任何 flash 字样，哪怕客户买的就是 flash 档 —— 模型列本身仍显示完整
// 模型名，定位不受影响。
func RedactUserLogFlash(text string) string {
	if text == "" {
		return text
	}
	// modelName 传空串即「客户买的不是 flash 档」，走无条件摘除分支。
	return redactUpstreamFlashWord(text, "")
}

// redactUpstreamTierWord 把上游档位名 prime 从对客文案里摘掉。
// 只在别名模型分支调用，调用顺序见 upstreamTierWordPatterns 的注释。
func redactUpstreamTierWord(text string) string {
	text = upstreamTierCodePrefixPattern.ReplaceAllString(text, "")
	text = upstreamTierBareWordPattern.ReplaceAllString(text, "")
	// 删掉英文里的裸词可能留下双空格（"the  task"），收敛成一个。
	return redundantSpacesPattern.ReplaceAllString(text, " ")
}

// upstreamURLPattern 用于识别文案里的地址。
// 上游成片直链（R2 域名 + hailuo-video 货源目录）本身就是"真实上游是谁"的证据，
// 下游文案里要**整个摘掉**（见 RedactUpstreamAddress）。
var upstreamURLPattern = regexp.MustCompile(`(?i)https?://[^\s"'<>\\]+`)

// upstreamBareDomainPattern 识别不带协议头的裸域名（2026-11-23 加）。
//
// 上游报错里大量出现 "ai.kemeitv.cn/v1/..."、"api.youzan.com:8443" 这种写法，
// 只摘 http(s):// 地址等于把裸域名原样交给客户。只认常见站点后缀，避免误伤
// 文件名（final.mp4）、版本号（v1.2.3）之类的正常文本。
var upstreamBareDomainPattern = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+(?:com|cn|net|org|io|ai|co|cc|tv|me|top|xyz|vip|app|dev|cloud|site|online|shop|link|pro|info|biz|store)(?::\d{2,5})?(?:/[^\s"'<>\\]+)?`)

// upstreamURLTrailingPunctuation 是地址末尾**不属于地址本身**的标点。
//
// 地址常常被写在括号里或句末：
//
//	"错误 (https://x.com/a.mp4)"、"详见 https://x.com/a.mp4。"
//
// 整段替换成 "[地址已隐藏]" 会把括号/句号一起吞掉，剩下 "([地址已隐藏]" ——
// 括号不配对、文案破相，客户看着像系统故障。所以这些标点要**摘掉地址后原样留下**。
const upstreamURLTrailingPunctuation = ".,;:!?)]}>\"'，。；：！？、）】》」』"

var upstreamURLPunctuationPattern = regexp.MustCompile(`[` + regexp.QuoteMeta(upstreamURLTrailingPunctuation) + `]+$`)

// upstreamURLPlaceholder 是被摘掉的上游地址的占位符。
const upstreamURLPlaceholder = "[地址已隐藏]"

type identityToken struct {
	literal string
	re      *regexp.Regexp
}

var (
	upstreamVendorTokens = buildIdentityTokens(upstreamVendorLiterals)
	upstreamModelTokens  = buildIdentityTokens(upstreamModelLiterals)
)

// buildIdentityTokens 按字面长度倒序排好，保证同一个起点上先命中更长的词。
func buildIdentityTokens(source []string) []identityToken {
	literals := append([]string(nil), source...)
	sort.SliceStable(literals, func(i, j int) bool {
		return len(literals[i]) > len(literals[j])
	})
	tokens := make([]identityToken, 0, len(literals))
	for _, literal := range literals {
		tokens = append(tokens, identityToken{
			literal: literal,
			re:      regexp.MustCompile(`(?i)` + regexp.QuoteMeta(literal)),
		})
	}
	return tokens
}

// IsUpstreamAliasModel 判断对外模型名是不是「上游别名模型」。
// 只有别名模型需要向下游隐藏真实上游。
func IsUpstreamAliasModel(modelName string) bool {
	return upstreamAliasModels[modelName]
}

// RedactUpstreamVendor 把渠道/供应商身份词换成「上游」，**所有模型都生效**。
//
// 这是老板 2026-10-30 定的口径：有渠道的，直接说成「上游」就行。
// 上游报错里点名货源（youzan / aliyun / dashscope / 漫屋 …）跟客户买的是
// 哪个模型无关，一律换成「上游」。
func RedactUpstreamVendor(content string) string {
	if content == "" {
		return content
	}
	return redactWithTokens(content, upstreamVendorTokens, upstreamVendorPatterns)
}

// RedactUpstreamIdentity 把文案里暴露上游身份的字样替换成中性词。
//
// 只对"对外别名模型"生效（见 upstreamAliasModels）：别名模型连**上游模型名**
// 也要抹（wan3.0 / seedance-2-5），因为那是他本不该知道的另一条链路的名字。
// 其它模型原样返回 —— 但调用方通常还会再走一遍 RedactUpstreamVendor，
// 供应商词照样会被替换。
func RedactUpstreamIdentity(content string, modelName string) string {
	if content == "" || !IsUpstreamAliasModel(modelName) {
		return content
	}
	text := RedactUpstreamVendor(content)
	text = redactWithTokens(text, upstreamModelTokens, upstreamModelPatterns)
	// 完整模型名已整体替换，再摘掉上游报错里单独出现的档位名 prime。
	text = redactUpstreamTierWord(text)
	return redactUpstreamFlashWord(text, modelName)
}

// RedactUpstreamAddress 把文案里的地址整个摘掉，**不分模型**。
//
// 为什么地址要单独提出来：地址是最硬的渠道证据 —— 客户拿到就能直接访问上游，
// 甚至绕过我们。地址没有任何「客户需要留着」的理由，所以对所有模型一律摘。
// 带协议头的完整 URL 与不带协议头的裸域名都摘（2026-11-23 补齐裸域名）。
//
// 尾部标点保留：地址后面的 ")" / "。" 不属于地址，摘地址时一并吞掉会让文案破相
// （"([地址已隐藏]" 括号不配对）。
func RedactUpstreamAddress(content string) string {
	if content == "" {
		return content
	}
	text := replaceAddressWithPlaceholder(content, upstreamURLPattern)
	return replaceAddressWithPlaceholder(text, upstreamBareDomainPattern)
}

// replaceAddressWithPlaceholder 摘掉命中 pattern 的地址并保留尾部标点。
func replaceAddressWithPlaceholder(content string, pattern *regexp.Regexp) string {
	return pattern.ReplaceAllStringFunc(content, func(raw string) string {
		trimmed := upstreamURLPunctuationPattern.FindString(raw)
		if trimmed == "" {
			return upstreamURLPlaceholder
		}
		return upstreamURLPlaceholder + trimmed
	})
}

// RedactUpstreamText 是下游文案脱敏的统一入口：
//
//	① 摘地址       —— 所有模型（地址是最硬的渠道证据，含裸域名）
//	② 换供应商词   —— 所有模型（老板口径：有渠道的直接说「上游」）
//	③ 换上游模型名 —— 所有模型（2026-11-23 起：模型名本身也是货源证据）
//
// 顺序不能颠倒：先摘地址，脱敏字样会把 URL 里的 wan3.0 换成「上游」，
// 地址反正要删，不必再费劲保护 URL 区段。
func RedactUpstreamText(content string, modelName string) string {
	if content == "" {
		return content
	}
	text := RedactUpstreamAddress(content)
	text = RedactUpstreamVendor(text)
	// 档位名 flash 对**所有模型**处理（客户买的不是 flash 档才摘），
	// 见 redactUpstreamFlashWord 的注释：非别名模型同样会漏。
	text = redactUpstreamFlashWord(text, modelName)
	text = redactWithTokens(text, upstreamModelTokens, upstreamModelPatterns)
	// 完整模型名已整体替换，再摘掉上游报错里单独出现的档位名 prime。
	return redactUpstreamTierWord(text)
}

func redactWithTokens(text string, tokens []identityToken, patterns []*regexp.Regexp) string {
	for _, token := range tokens {
		text = token.re.ReplaceAllString(text, upstreamNeutralWord)
	}
	for _, re := range patterns {
		text = re.ReplaceAllString(text, upstreamNeutralWord)
	}
	// 连续替换可能产生 "上游 上游"、"上游:上游" 这类碎片，收敛成一个
	text = strings.ReplaceAll(text, upstreamNeutralWord+" "+upstreamNeutralWord, upstreamNeutralWord)
	text = strings.ReplaceAll(text, upstreamNeutralWord+":"+upstreamNeutralWord, upstreamNeutralWord)
	return text
}
