package model

import "strings"

// ════════════════════════════════════════════════════════════════════════════
// 上游平台展示名脱敏（2026-12-09 老板口径）
// ════════════════════════════════════════════════════════════════════════════
//
// 口径原话：「tk 平台的字眼过滤掉，别的不变」。Worker / ArcReel 的失败文案
// 里会直接写平台展示名，生产实测（老机 logs.id=38253）：
//
//	TikTok 远端为图生视频链路，至少需要 1 张参考图，本次派单 0 张，任务未提交
//
// 这句经 ArcReel 原样回传到网关，落到 tasks.fail_reason、退款日志 other.reason、
// task_logs.payload.fail_reason 与客户读到的 fail_reason —— 白标站点不该让客户
// 看到上游是谁。**只删词**：原因、动作、素材/时长限制一律不改，客户读到的还是
// 同一句解释。
//
// 与同目录的 RedactInternalRouteShell / RedactNetworkError 分工：
//   - 本函数管**平台展示名**，无条件删词（不依赖模型别名/线路判定）；
//   - **只在客户可见出口调用**：formatUserLogs（客户日志 Content / Other.reason）、
//     TaskModel2Dto、redactAliasOpenAIVideo / replaceOpenAIVideoModel、
//     respondTaskError。数据库（tasks.fail_reason / logs.other.reason）与管理员面
//     （GetAllLogs / TaskModel2DtoForAdmin）保留原文 —— 2026-12-09 原则
//     「开发排查要知道，只是用户看不到」：写进 NormalizeFailureReason 就查不到
//     到底是哪个平台失败的。

// upstreamPlatformWords 是失败原因里**不允许出现**的上游平台名。
//
// ⚠️ **区分大小写**，只删展示名 `TikTok`（Worker 的 platformDisplayName 就返回它）。
// 小写 `tiktok` 是平台 id / 域名 / 上游模型名的一部分（ads.tiktok.com、
// tiktok-seedance-2.0、tiktok-symphony），一刀切会把客户看到的地址与模型名删成
// 残句 —— 与 RedactInternalRouteShell 的「宁漏勿误伤」同一条口径。
// 要扩白标就加展示名（大写形式），不要加小写 id。
var upstreamPlatformWords = []string{"TikTok"}

// RedactUpstreamPlatformWords 删掉文案里的上游平台展示名。
//
// 只删词：先连一个尾随空格一起删（「TikTok 远端…」→「远端…」），再兜底删
// 无空格的相邻形态（「TikTok模型…」→「模型…」）。没命中时**原样返回**——
// 这条函数坐在任务错误文案与失败原因的必经路径上，不改措辞也不改空白，
// 才能做到「别的不变」。
func RedactUpstreamPlatformWords(text string) string {
	if text == "" {
		return text
	}
	out := text
	for _, word := range upstreamPlatformWords {
		out = strings.ReplaceAll(out, word+" ", "")
		out = strings.ReplaceAll(out, word, "")
	}
	if out == text {
		return text
	}
	return strings.TrimSpace(out)
}
