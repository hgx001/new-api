package taskcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 2026-12-09 原则：**开发排查要能看到平台名，只是用户看不到**。
// 所以这里写入（tasks.fail_reason / 退款日志 / task_logs）时保留原文；
// 删词只发生在客户可见出口（model.RedactUpstreamPlatformWords，见
// relay_task.go / log.go / respondTaskError 的脱敏链）。
func TestNormalizeFailureReasonKeepsPlatformNameForAdmins(t *testing.T) {
	in := "TikTok 远端为图生视频链路，至少需要 1 张参考图"
	require.Equal(t, in, NormalizeFailureReason(in))

	// 空原因与上游兜底占位仍然落内容审核文案（行为不变）。
	require.Equal(t, ReasonContentModeration, NormalizeFailureReason(""))
	require.Equal(t, ReasonContentModeration, NormalizeFailureReason("task failed"))
	// 只有首尾空白被收敛（原行为）。
	require.Equal(t, "远端为图生视频链路", NormalizeFailureReason("  远端为图生视频链路  "))
}
