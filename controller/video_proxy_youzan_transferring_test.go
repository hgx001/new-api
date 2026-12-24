package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 缩短等待参数，避免单测真空等 90 秒。
func shortenYouzanProxyWait(t *testing.T) {
	t.Helper()
	oldBudget, oldPoll, oldDelay := youzanProxyArtifactWaitBudget, youzanProxyArtifactWaitPoll, youzanSignedURLRetryDelay
	youzanProxyArtifactWaitBudget = 40 * time.Millisecond
	youzanProxyArtifactWaitPoll = 2 * time.Millisecond
	youzanSignedURLRetryDelay = time.Millisecond
	t.Cleanup(func() {
		youzanProxyArtifactWaitBudget, youzanProxyArtifactWaitPoll = oldBudget, oldPoll
		youzanSignedURLRetryDelay = oldDelay
	})
}

// 公开取片路径必须保持 200/206 语义（下游设计红线：不要把 409 加到 /content）。
// 产物 transferring 时不换失败码，而是原地等到签名就绪后直出。
func TestYouzanProxyVideoTarget_WaitsForArtifactInsteadOfFailing(t *testing.T) {
	initHTTPClient(t)
	shortenYouzanProxyWait(t)

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) < 3 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":          "completed",
				"delivery_status": "transferring",
				"progress":        100,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":          "completed",
			"delivery_status": "ready",
			"video_url":       srvURL(r) + "/v1/videos/task_tr_wait/content?archive_exp=1&archive_sig=ok",
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_tr_wait", `{"status":"completed","delivery_status":"transferring"}`, "z-seedance-2.6")
	got, needsAuth := youzanProxyVideoTarget(context.Background(), srv.URL, "sk-chan", "", task)
	require.Equal(t, srv.URL+"/v1/videos/task_tr_wait/content?archive_exp=1&archive_sig=ok", got)
	assert.False(t, needsAuth, "签名直链不该再带渠道密钥")
	assert.GreaterOrEqual(t, atomic.LoadInt32(&hits), int32(3), "应轮询到就绪为止")
}

// 等满预算仍未就绪时，回落 /content + 渠道密钥（与改造前语义一致），
// 不能改成 409 之类的非 2xx。
func TestYouzanProxyVideoTarget_FallsBackAfterWaitBudget(t *testing.T) {
	initHTTPClient(t)
	shortenYouzanProxyWait(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":          "completed",
			"delivery_status": "transferring",
			"progress":        100,
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_tr_budget", `{"status":"completed","delivery_status":"transferring"}`, "z-seedance-2.6")
	got, needsAuth := youzanProxyVideoTarget(context.Background(), srv.URL, "sk-chan", "", task)
	require.Equal(t, srv.URL+"/v1/videos/task_tr_budget/content", got)
	assert.True(t, needsAuth, "回落 /content 仍需带渠道密钥")
}

// srvURL 拿回源地址（httptest 的 server 变量在 handler 内不可见，用请求 Host 拼）。
func srvURL(r *http.Request) string {
	return "http://" + r.Host
}
