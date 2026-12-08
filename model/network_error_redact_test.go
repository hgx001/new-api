package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRedactNetworkError_网络错误码被换成中性表述 是这条规则的核心断言：
// 生产实测 logs.id=36626 的 other.reason 就是
// "改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR"，
// tasks.fail_reason（task_udENWhGMxgtClODoUwwHrGZwuNavx46y）同款。
func TestRedactNetworkError_网络错误码被换成中性表述(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "Chromium 网络错误命名空间",
			in:   "改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR",
			want: "改派线路产物物化失败：网络异常",
		},
		{
			name: "net:: 前缀 + 其它错误码",
			in:   "net::ERR_CONNECTION_RESET",
			want: "网络异常",
		},
		{
			name: "下划线写法",
			in:   "net::ERR_CONNECTION_REFUSED",
			want: "网络异常",
		},
		{
			name: "裸 HTTP2 协议错误（无 net:: 前缀）",
			in:   "HTTP2_PROTOCOL_ERROR",
			want: "网络异常",
		},
		{
			name: "连字符写法",
			in:   "HTTP-2-PROTOCOL-ERROR",
			want: "网络异常",
		},
		{
			name: "裸 Node 错误码",
			in:   "read ECONNRESET",
			want: "read 网络异常",
		},
		{
			name: "连接超时",
			in:   "ETIMEDOUT",
			want: "网络异常",
		},
		{
			name: "管道关闭",
			in:   "EPIPE",
			want: "网络异常",
		},
		{
			name: "socket hang up 短语",
			in:   "socket hang up",
			want: "网络异常",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactNetworkError(tc.in)
			assert.Equal(t, tc.want, got)
			assert.NotContains(t, strings.ToLower(got), "net::err",
				"残留 net:: 前缀就等于没脱敏")
		})
	}
}

// TestRedactNetworkError_不误伤正常文案 是精度守卫。
//
// 判据宁可漏（文案没摘干净只是不够干净），也不能把客户的正常描述
// 改成看不懂的样子 —— 那比不脱敏更糟。
func TestRedactNetworkError_不误伤正常文案(t *testing.T) {
	safe := []string{
		"提示词包含受限内容，请调整后重试",
		"视频生成失败",
		"您的余额不足，请充值",
		"参数 seconds 必须是数字",
		// 大小写混合的正常英文句子里不出现错误码形态
		"connection reset by peer",
		"timeout while waiting",
		// 中文里"net"后接汉字不是错误码
		"net 上行带宽不足",
		"网络异常，请稍后重试",
	}
	for _, s := range safe {
		assert.Equal(t, s, RedactNetworkError(s),
			"正常文案不该被改写：%q", s)
	}
}

// TestRedactNetworkError_空串与幂等 是边界守卫。
func TestRedactNetworkError_空串与幂等(t *testing.T) {
	assert.Equal(t, "", RedactNetworkError(""))

	once := RedactNetworkError("改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR")
	twice := RedactNetworkError(once)
	assert.Equal(t, once, twice, "脱敏必须幂等，重复调用不能把文案改坏")
	assert.NotContains(t, once, "net::")
}

// TestRedactNetworkError_连续错误码不产生碎片 守卫。
func TestRedactNetworkError_连续错误码不产生碎片(t *testing.T) {
	got := RedactNetworkError("net::ERR_A net::ERR_B")
	assert.Equal(t, "网络异常", got)
	assert.NotContains(t, got, "网络异常 网络异常")
}
