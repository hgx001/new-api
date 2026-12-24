package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 2026-12-24 生产实障：有赞任务已 completed、产物仍 delivery=transferring 时，
// /v1/videos/{id}/content 不能把「未就绪」当成上游 502 回给客户端（客户端会当
// 服务故障持续重试）。必须回 409 artifact_transferring + retry_after，与票据接口同口径。
func TestYouzanProxyVideoTarget_TransferringReturns409(t *testing.T) {
	initHTTPClient(t)
	oldDelay := youzanSignedURLRetryDelay
	youzanSignedURLRetryDelay = time.Millisecond
	t.Cleanup(func() { youzanSignedURLRetryDelay = oldDelay })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":          "completed",
			"delivery_status": "transferring",
			"progress":        100,
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_tr_proxy", `{"status":"completed","delivery_status":"transferring"}`, "z-seedance-2.6")
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/task_tr_proxy/content", nil)

	videoURL, needsAuth, ok := youzanProxyVideoTarget(c, srv.URL, "sk-chan", "", task)
	require.False(t, ok, "产物未就绪应已写 409 响应并终止取片")
	assert.Empty(t, videoURL)
	assert.False(t, needsAuth)
	assert.Equal(t, http.StatusConflict, recorder.Code)
	assert.Equal(t, "15", recorder.Header().Get("Retry-After"))

	var body map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, "artifact_transferring", body["code"])
	assert.EqualValues(t, 15, body["retry_after"])
	assert.NotEmpty(t, body["message"])
}

// 非「未就绪」错误（上游 401/500 等）保持原行为：回落 /content + 渠道密钥，
// 由上游状态码决定成败，不改成 409。
func TestYouzanProxyVideoTarget_OtherErrorFallsBackToContent(t *testing.T) {
	initHTTPClient(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	task := newYouzanTask("task_fb_proxy", `{"status":"completed"}`, "z-seedance-2.6")
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/task_fb_proxy/content", nil)

	videoURL, needsAuth, ok := youzanProxyVideoTarget(c, srv.URL, "sk-chan", "", task)
	require.True(t, ok)
	assert.Equal(t, srv.URL+"/v1/videos/task_fb_proxy/content", videoURL)
	assert.True(t, needsAuth, "回落 /content 仍需带渠道密钥")
	assert.Zero(t, recorder.Body.Len(), "非未就绪错误不应写响应体")
}
