package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newYouzanTask 造一个有赞渠道任务：Data 是上游成功回包（可能带/不带直链），
// PrivateData.UpstreamTaskID 是上游真实 id。
func newYouzanTask(taskID, data, upstreamModel string) *model.Task {
	return &model.Task{
		TaskID: taskID,
		Data:   []byte(data),
		Properties: model.Properties{
			UpstreamModelName: upstreamModel,
		},
		PrivateData: model.TaskPrivateData{UpstreamTaskID: taskID},
	}
}

// 回包里已有第三方 CDN 直链（seedance-kivo 这类）时，必须直接用，不能再回查上游 ——
// 回查既多一次网络往返，也会把本来能用的直链耽误掉。
func TestResolveYouzanVideoURL_PrefersStoredArtifact(t *testing.T) {
	initHTTPClient(t)

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed"})
	}))
	defer srv.Close()

	task := newYouzanTask("task_art001", `{"video_url":"https://ai-video.chenszm.cn/task-artifacts/out.mp4"}`, "seedance-2.5-kivo")
	got, needsAuth, err := resolveYouzanVideoURL(context.Background(), srv.URL, "sk-chan", "", task)
	require.NoError(t, err)
	require.Equal(t, "https://ai-video.chenszm.cn/task-artifacts/out.mp4", got)
	require.False(t, needsAuth)
	require.Zero(t, atomic.LoadInt32(&hits), "有稳定直链时不该再回查上游")
}

// ⚠️ 2026-12-17 生产实障：hk-wan3（有赞同渠道、但不是 happywan）成功回包里
// 只有 delivery_status=transferring、没有 url；上游 /content 带渠道密钥回 401，
// 而现查任务详情能拿到可用的签名直链。旧实现只给 happywan 现查 → hk-wan3 取片 502。
func TestResolveYouzanVideoURL_SignsNonHappyWanTask(t *testing.T) {
	initHTTPClient(t)

	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":     "task_hk001",
			"status": "completed",
			// 成功回包时还是 transferring：这就是库里 Data 的真实形态（没有 url）。
			"delivery_status": "ready",
			"video_url":       "https://api.youzan666.vip/v1/videos/task_hk001/content?archive_exp=2&archive_sig=fresh",
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_hk001", `{"status":"completed","progress":100,"delivery_status":"transferring"}`, "hk-wan3")
	got, needsAuth, err := resolveYouzanVideoURL(context.Background(), srv.URL, "sk-chan-secret", "", task)
	require.NoError(t, err)
	require.Equal(t, "https://api.youzan666.vip/v1/videos/task_hk001/content?archive_exp=2&archive_sig=fresh", got)
	require.False(t, needsAuth, "签名直链自带凭证，不能再带渠道密钥")
	require.Equal(t, "Bearer sk-chan-secret", gotAuth)
	require.Equal(t, "/v1/videos/task_hk001", gotPath)
}

// 旧任务常常没有 upstream_model_name（Properties 为空）。签名解析不依赖模型名，
// 这类任务同样要能拿到签名直链，不能退化成 401 的裸 /content。
func TestResolveYouzanVideoURL_SignsTaskWithoutModelName(t *testing.T) {
	initHTTPClient(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":    "completed",
			"video_url": "https://api.youzan666.vip/v1/videos/task_old001/content?archive_exp=3&archive_sig=ok",
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_old001", `{"status":"completed"}`, "")
	got, needsAuth, err := resolveYouzanVideoURL(context.Background(), srv.URL, "sk-chan", "", task)
	require.NoError(t, err)
	require.Equal(t, "https://api.youzan666.vip/v1/videos/task_old001/content?archive_exp=3&archive_sig=ok", got)
	require.False(t, needsAuth)
}

// 2026-12-18 生产实障：happywan-prime 任务 completed 但 delivery_status=transferring，
// 任务详情里还没有 video_url，/content 带密钥又被 401 → 客户端探测连续 502 后
// 回退 SDK 单连接（11MB 下载 4 分钟）。这种「产物还没就绪」要短暂重试现签。
func TestResolveYouzanVideoURL_RetriesWhileArtifactTransferring(t *testing.T) {
	initHTTPClient(t)

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) == 1 {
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
			"video_url":       "https://api.youzan666.vip/v1/videos/task_tr001/content?archive_exp=4&archive_sig=ok",
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_tr001", `{"status":"completed","delivery_status":"transferring"}`, "happywan-prime")
	got, needsAuth, err := resolveYouzanVideoURL(context.Background(), srv.URL, "sk-chan", "", task)
	require.NoError(t, err)
	require.Equal(t, "https://api.youzan666.vip/v1/videos/task_tr001/content?archive_exp=4&archive_sig=ok", got)
	require.False(t, needsAuth)
	require.EqualValues(t, 2, atomic.LoadInt32(&hits), "应先回查一次再重试")
}

// 5xx 不是「产物未就绪」，不该重试：直接回落 /content，避免多等两轮。
func TestResolveYouzanVideoURL_DoesNotRetryServerError(t *testing.T) {
	initHTTPClient(t)

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	task := newYouzanTask("task_500", `{"status":"completed"}`, "happywan-prime")
	_, needsAuth, err := resolveYouzanVideoURL(context.Background(), srv.URL, "sk-chan", "", task)
	require.Error(t, err)
	require.NotErrorIs(t, err, errYouzanArtifactNotReady, "5xx 不是「产物未就绪」")
	require.True(t, needsAuth)
	require.EqualValues(t, 1, atomic.LoadInt32(&hits), "5xx 不在重试白名单")
}

// 回查失败（5xx/超时/无签名）时回落旧路径：<base>/v1/videos/<上游 id>/content + 渠道密钥，
// 让上游自己的状态码决定成败（调用方语义不变，仍是 502 而不是 500）。
func TestResolveYouzanVideoURL_FallsBackToContentWhenQueryFails(t *testing.T) {
	initHTTPClient(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	task := newYouzanTask("task_fb001", `{"status":"completed"}`, "hk-wan3")
	got, needsAuth, err := resolveYouzanVideoURL(context.Background(), srv.URL+"/", "sk-chan", "", task)
	require.Error(t, err)
	require.Equal(t, srv.URL+"/v1/videos/task_fb001/content", got)
	require.True(t, needsAuth, "回落路径仍要带渠道密钥（与改造前一致）")
}

// 上游回查给的是同 host、且**没有** archive_sig 的地址：说明它仍需渠道密钥，
// 不能当成签名直链裸取（否则 401）。
func TestResolveYouzanVideoURL_AddsAuthForUnsignedSameHostURL(t *testing.T) {
	initHTTPClient(t)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":    "completed",
			"video_url": srv.URL + "/v1/videos/task_sh001/content",
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_sh001", `{"status":"completed"}`, "some-youzan-model")
	got, needsAuth, err := resolveYouzanVideoURL(context.Background(), srv.URL, "sk-chan", "", task)
	require.NoError(t, err)
	assert.Equal(t, srv.URL+"/v1/videos/task_sh001/content", got)
	assert.True(t, needsAuth)
}
