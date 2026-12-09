package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 真实取证（2026-12-09 老机日志 id=38253）：ArcReel 把 Worker 的失败文案原样回传，
// 落到退款日志 reason 与 /v1/videos 的 fail_reason。客户能读到「TikTok」= 泄露上游。
func TestRedactUpstreamPlatformWordsDropsPlatformDisplayName(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{
			name: "实测退款原因（词在开头）",
			in:   "TikTok 远端为图生视频链路，至少需要 1 张参考图，本次派单 0 张，任务未提交",
			want: "远端为图生视频链路，至少需要 1 张参考图，本次派单 0 张，任务未提交",
		},
		{
			// DomPlatformScheduler 用「任务执行异常终止：${message}」包一层时，
			// 平台名跑到句子中间，这类也要删。
			name: "被外壳包住（词在中间）",
			in:   "任务执行异常终止：TikTok 远端不支持参考素材类型：reference_video，任务未提交",
			want: "任务执行异常终止：远端不支持参考素材类型：reference_video，任务未提交",
		},
		{
			name: "中文紧邻、无空格",
			in:   "TikTok模型选择失败，已阻止提交",
			want: "模型选择失败，已阻止提交",
		},
		{
			name: "没有平台名时逐字不变",
			in:   "远端为图生视频链路，至少需要 1 张参考图",
			want: "远端为图生视频链路，至少需要 1 张参考图",
		},
		{name: "空串", in: "", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, RedactUpstreamPlatformWords(tc.in))
		})
	}
}

// 「宁漏勿误伤」：小写 tiktok 是平台 id / 域名 / 上游模型名的一部分，
// 删掉会把客户看到的地址与模型名改成残句（同 RedactInternalRouteShell 的口径）。
func TestRedactUpstreamPlatformWordsKeepsLowercaseIdentifiers(t *testing.T) {
	untouched := []string{
		"https://ads.tiktok.com/business/creativecenter",
		"upstream tiktok-seedance-2.0 returned error",
		"tiktok 模型选择失败", // 将来若 Worker 改用小写写文案会漏删：宁可漏，不可改坏标识符
	}
	for _, in := range untouched {
		require.Equal(t, in, RedactUpstreamPlatformWords(in))
	}
}

// 没命中时连首尾空白都不动（「别的不变」）：这条函数坐在所有任务错误文案
// 与失败原因的必经路径上，不能顺手 trim 客户的原文。
func TestRedactUpstreamPlatformWordsLeavesUnmatchedTextByteIdentical(t *testing.T) {
	in := "  上游失败，请重试\n"
	assert.Equal(t, in, RedactUpstreamPlatformWords(in))
}
