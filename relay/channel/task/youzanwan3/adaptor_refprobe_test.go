package youzanwan3

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/require"
)

// 2026-12-17 / 12-18 生产实障：new-api 提交前探测参考图（GET 前 2MB 读尺寸）时，
// arcmedia CDN 边缘偶发把连接 RST，客户端只看到 400 invalid_image
// 「参考图读取失败: connection reset by peer」，任务没提交、用户要重试。
// 探针必须对**瞬态**网络错误重试一次；4xx（图确实不可用）不重试。
func TestProbeReferenceImageRetriesTransientConnectionReset(t *testing.T) {
	allowLoopbackFetchForTest(t)
	good := testReferenceImagePNG(t, 854, 480)

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) == 1 {
			// 不写响应直接断开 TCP：客户端读到 EOF，等价于 CDN 边缘 RST。
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(good)
	}))
	defer server.Close()

	adaptor := &TaskAdaptor{}
	err := adaptor.validateReferenceImages(context.Background(), []relaycommon.TaskMedia{
		{Type: "reference_image", URL: server.URL + "/ref.png"},
	})
	require.NoError(t, err, "瞬断后应重试并成功")
	require.EqualValues(t, 2, atomic.LoadInt32(&hits))
}

// 5xx 属于上游瞬态，也应该重试一次。
func TestProbeReferenceImageRetriesServerError(t *testing.T) {
	allowLoopbackFetchForTest(t)
	good := testReferenceImagePNG(t, 854, 480)

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(good)
	}))
	defer server.Close()

	adaptor := &TaskAdaptor{}
	err := adaptor.validateReferenceImages(context.Background(), []relaycommon.TaskMedia{
		{Type: "reference_image", URL: server.URL + "/ref.png"},
	})
	require.NoError(t, err, "5xx 后应重试并成功")
	require.EqualValues(t, 2, atomic.LoadInt32(&hits))
}

// 4xx（地址失效 / 权限不足）重试没有意义，只能浪费 20 秒预算：必须只请求一次。
func TestProbeReferenceImageDoesNotRetryClientError(t *testing.T) {
	allowLoopbackFetchForTest(t)

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	adaptor := &TaskAdaptor{}
	err := adaptor.validateReferenceImages(context.Background(), []relaycommon.TaskMedia{
		{Type: "reference_image", URL: server.URL + "/missing.png"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "HTTP 404")
	require.EqualValues(t, 1, atomic.LoadInt32(&hits), "4xx 不应重试")
}
