package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// happywan 两档的成片只能靠 archive_exp/archive_sig 签名取（裸地址带渠道密钥
// 实测 401），而签名约 10 分钟就过期。取片代理因此每次都要回查一次任务、
// 拿当次刷新的签名 —— 这个测试锁住「回查时优先用 video_url、并且确实带了渠道密钥」。
func TestResolveHappyWanSignedURLUsesFreshSignature(t *testing.T) {
	initHTTPClient(t)

	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":     "task_up001",
			"status": "completed",
			// 回包里 url / video_url 是同一份签名；这里故意给不同值，
			// 确认取的是 video_url（上游专节里它才是成片字段）。
			"url":       "https://api.youzan666.vip/v1/videos/task_up001/content?archive_exp=1&archive_sig=stale",
			"video_url": "https://api.youzan666.vip/v1/videos/task_up001/content?archive_exp=2&archive_sig=fresh",
		})
	}))
	defer srv.Close()

	signed, err := resolveHappyWanSignedURL(srv.URL, "sk-channel-secret", "task_up001", "")
	require.NoError(t, err)
	assert.Equal(t, "https://api.youzan666.vip/v1/videos/task_up001/content?archive_exp=2&archive_sig=fresh", signed)
	assert.Equal(t, "Bearer sk-channel-secret", gotAuth, "回查任务详情必须带渠道密钥")
	assert.Equal(t, "/v1/videos/task_up001", gotPath)
}

// 回查失败（上游 401 / 无签名）必须报错，不能返回一个空地址让后面的回源
// 拿去拼出「请求了本站根路径」这种更隐蔽的故障。
func TestResolveHappyWanSignedURLRejectsUnusableAnswers(t *testing.T) {
	initHTTPClient(t)

	unauthorized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"unauthorized"}}`))
	}))
	defer unauthorized.Close()

	_, err := resolveHappyWanSignedURL(unauthorized.URL, "sk-x", "task_up002", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "401")

	noURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "task_up003", "status": "completed"})
	}))
	defer noURL.Close()

	_, err = resolveHappyWanSignedURL(noURL.URL, "sk-x", "task_up003", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no usable signed content url")
}
