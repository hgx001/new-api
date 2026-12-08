package model

import (
	"regexp"
	"strings"
)

// networkErrorPatterns 是**网络层技术细节**的脱敏规则。
//
// 为什么遮这些：这些串是浏览器/Node 的底层网络错误码，客户拿到手既看不懂，
// 又能从中反推内部实现（"ERR_HTTP2_PROTOCOL_ERROR" 直接说明我们走的是
// HTTP/2 且连接被重置；"net::ERR_" 前缀直接说明是 Chromium 内核）。
//
// ⚠️ 更要紧的是**组合泄漏**：生产实测 logs.id=36626 的 reason 是
//
//	"改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR"
//
// 这两样拼在一起，等于把内部改派链路 + 我们的传输层实现一起告诉客户。
// 单独遮掉线路代号还不够 —— 剩下的错误码仍然暴露实现细节。
//
// 判据口径：只匹配**明确的错误码形态**，不做泛化。
//   - "net::" 前缀是 Chromium 的网络错误命名空间，一眼可辨，不会误伤。
//   - 裸错误码（ECONNRESET 等）必须全大写全词，正常的英文句子里
//     "etimedout" 这种写法不存在，所以裸匹配安全。
//   - "socket hang up" 是 HTTP 客户端的固定短语，中文文案里不会出现。
var networkErrorPatterns = []*regexp.Regexp{
	// Chromium 网络错误命名空间：net::ERR_CONNECTION_RESET /
	// net::ERR_HTTP2_PROTOCOL_ERROR / net::ERR_STREAM_PREMATURE_CLOSE …
	regexp.MustCompile(`(?i)\bnet::ERR_[A-Z0-9_]+`),
	// Node/Chromium 常见裸错误码。
	regexp.MustCompile(`\b(?:ECONNRESET|ECONNREFUSED|ECONNABORTED|EPIPE|ETIMEDOUT|EHOSTUNREACH|ENETUNREACH|ENETDOWN)\b`),
	// HTTP/2 协议错误：有时不带 net:: 前缀，只写 HTTP2_PROTOCOL_ERROR。
	// 分隔符允许混合（HTTP2_PROTOCOL_ERROR / HTTP-2-PROTOCOL-ERROR）——
	// 不同层的错误封装写法不统一，三种都见过。
	regexp.MustCompile(`(?i)\bHTTP[-_]?2[-_]?PROTOCOL[-_]?ERROR\b`),
	// HTTP 客户端固定短语。
	regexp.MustCompile(`(?i)\bsocket hang up\b`),
}

// networkErrorReplacement 是网络层错误的统一中性表述。
//
// 为什么不是「上游」：供应商身份词用「上游」是因为要表达"是上游的错"；
// 这里表达的是"传输层出了故障"，跟供应商是谁无关，用「网络异常」更准确，
// 也不会额外暗示货源。
const networkErrorReplacement = "网络异常"

// RedactNetworkError 把文案里的网络层技术细节换成中性表述。
//
// 为什么单独一个函数而不是塞进 upstream_redact.go：
// 上游身份脱敏（RedactUpstreamVendor / RedactUpstreamIdentity）回答的是
// "这是谁家的"，本函数回答的是"这是哪一层坏了"。两件事的口径不同，
// 混在一起会让「所有模型都换供应商词」这条全局规则被误读成
// "所有文案细节都该被抹掉"。
//
// 出口范围：**只用于对客可见文案**（客户日志、任务失败原因、提交失败报错）。
// 管理员排障面（GetAllLogs 原始数据、数据库原文）不走这里，仍看得到原文 ——
// 排障时需要知道究竟是 HTTP2 协议错还是连接重置。
func RedactNetworkError(content string) string {
	if content == "" {
		return content
	}
	text := content
	for _, re := range networkErrorPatterns {
		text = re.ReplaceAllString(text, networkErrorReplacement)
	}
	// 连续替换可能产生 "网络异常、网络异常" 这类碎片，收敛成一个。
	text = strings.ReplaceAll(text, networkErrorReplacement+"、"+networkErrorReplacement, networkErrorReplacement)
	text = strings.ReplaceAll(text, networkErrorReplacement+" "+networkErrorReplacement, networkErrorReplacement)
	return text
}
