package scripts

// 用生产库真实数据验证内部改派线路痕迹的脱敏（2026-12-08）。
//
// 这是一个**离线验证器**，不是单元测试：它读 scripts/_verify_internal_route_redact.py
// 从生产库拉下来的真实记录，跑一遍 model 包的脱敏函数，把「原文 → 脱敏后」
// 打出来供人工核对。
//
// 运行：
//	go test ./scripts/ -run TestVerifyInternalRouteRedactRealData -v
//
// 输入文件：/tmp/internal_route_redact_input.json（Windows 上是 %TEMP%）

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/model"
)

type realLog struct {
	ID        int    `json:"id"`
	Type      int    `json:"type"`
	ModelName string `json:"model_name"`
	Content   string `json:"content"`
	ChannelID int    `json:"channel_id"`
	Other     string `json:"other"`
}

type realTask struct {
	TaskID     string      `json:"task_id"`
	Status     string      `json:"status"`
	Platform   interface{} `json:"platform"`
	ChannelID  int         `json:"channel_id"`
	FailReason string      `json:"fail_reason"`
}

type realInput struct {
	Logs  []realLog  `json:"logs"`
	Tasks []realTask `json:"tasks"`
}

// internalRouteForbidden 是绝不能出现在客户可见文案里的内部标记。
var internalRouteForbidden = []string{
	"T3 线路", "T5 线路", "kivo 线路", "改派线路", "原线路", "班车",
	"T3-seedance-2.5-flash 生成失败", "T3-seedance-2.5-flash 提交失败",
	"seedance-2.5-kivo 生成失败",
}

// networkErrorForbidden 是绝不能出现在客户可见文案里的网络层技术细节。
//
// 生产实测 logs.id=36626 的 other.reason 与 tasks.fail_reason
// （task_udENWhGMxgtClODoUwwHrGZwuNavx46y）都带 net::ERR_HTTP2_PROTOCOL_ERROR。
var networkErrorForbidden = []string{
	"net::ERR_", "HTTP2_PROTOCOL_ERROR", "HTTP-2-PROTOCOL-ERROR",
	"ECONNRESET", "ECONNREFUSED", "ETIMEDOUT", "EPIPE",
	"socket hang up",
}

func loadRealInput(t *testing.T) realInput {
	t.Helper()
	paths := []string{
		filepath.Join(os.TempDir(), "internal_route_redact_input.json"),
		"/tmp/internal_route_redact_input.json",
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var in realInput
		if err := json.Unmarshal(data, &in); err != nil {
			t.Fatalf("解析 %s 失败：%v", p, err)
		}
		return in
	}
	t.Skip("没有生产数据输入文件（先跑 scripts/_verify_internal_route_redact.py）")
	return realInput{}
}

// TestVerifyInternalRouteRedactRealData 用生产真实记录验证脱敏。
func TestVerifyInternalRouteRedactRealData(t *testing.T) {
	in := loadRealInput(t)

	t.Logf("生产样本：%d 条日志、%d 条任务", len(in.Logs), len(in.Tasks))

	leaked := 0
	for _, l := range in.Logs {
		// 客户日志出口：Content 与 Other.reason 都过一遍**完整脱敏链**。
		// 链的顺序与 model/log.go 的 formatUserLogs 一致：
		// RedactUpstreamText → RedactUserLogFlash → RedactInternalRouteShell
		// → RedactNetworkError
		gotContent := model.RedactNetworkError(
			model.RedactInternalRouteShell(
				model.RedactUserLogFlash(
					model.RedactUpstreamText(l.Content, l.ModelName))))

		var otherMap map[string]interface{}
		_ = json.Unmarshal([]byte(l.Other), &otherMap)
		gotReason := ""
		if raw, ok := otherMap["reason"].(string); ok {
			gotReason = model.RedactNetworkError(
				model.RedactInternalRouteShell(
					model.RedactUserLogFlash(
						model.RedactUpstreamText(raw, l.ModelName))))
		}

		for _, bad := range internalRouteForbidden {
			if contains(gotContent, bad) {
				leaked++
				t.Errorf("logs.id=%d Content 仍含 %q\n  原文: %s\n  脱敏: %s",
					l.ID, bad, l.Content, gotContent)
			}
			if contains(gotReason, bad) {
				leaked++
				t.Errorf("logs.id=%d other.reason 仍含 %q\n  原文: %s\n  脱敏: %s",
					l.ID, bad, rawOf(otherMap), gotReason)
			}
		}
		for _, bad := range networkErrorForbidden {
			if contains(gotContent, bad) {
				leaked++
				t.Errorf("logs.id=%d Content 仍含网络错误码 %q\n  原文: %s\n  脱敏: %s",
					l.ID, bad, l.Content, gotContent)
			}
			if contains(gotReason, bad) {
				leaked++
				t.Errorf("logs.id=%d other.reason 仍含网络错误码 %q\n  原文: %s\n  脱敏: %s",
					l.ID, bad, rawOf(otherMap), gotReason)
			}
		}

		t.Logf("logs.id=%d model=%s\n  Content 原文: %s\n  Content 脱敏: %s\n  reason 原文: %s\n  reason 脱敏: %s",
			l.ID, l.ModelName, l.Content, gotContent, rawOf(otherMap), gotReason)
	}

	for _, tsk := range in.Tasks {
		got := model.RedactNetworkError(
			model.RedactInternalRouteShell(
				model.RedactUpstreamText(tsk.FailReason, "")))
		for _, bad := range internalRouteForbidden {
			if contains(got, bad) {
				leaked++
				t.Errorf("task %s fail_reason 仍含 %q\n  原文: %s\n  脱敏: %s",
					tsk.TaskID, bad, tsk.FailReason, got)
			}
		}
		for _, bad := range networkErrorForbidden {
			if contains(got, bad) {
				leaked++
				t.Errorf("task %s fail_reason 仍含网络错误码 %q\n  原文: %s\n  脱敏: %s",
					tsk.TaskID, bad, tsk.FailReason, got)
			}
		}
		t.Logf("task %s\n  fail_reason 原文: %s\n  fail_reason 脱敏: %s",
			tsk.TaskID, tsk.FailReason, got)
	}

	if leaked > 0 {
		t.Fatalf("生产数据里仍有 %d 处内部线路痕迹没被摘掉", leaked)
	}
	t.Log("✅ 生产真实数据的内部线路痕迹全部摘掉")
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func rawOf(m map[string]interface{}) string {
	if m == nil {
		return ""
	}
	raw, _ := m["reason"].(string)
	return raw
}
