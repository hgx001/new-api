package controller

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// TestVideoProxyHTTP1Client_DisablesHTTP2OnClone 覆盖本改动的核心契约：
// 取片字节流必须走 HTTP/1.1（每个并发 Range 请求独立 TCP），且不能就地改坏
// service 层共享的 client（其它调用方仍需要 HTTP/2）。
func TestVideoProxyHTTP1Client_DisablesHTTP2OnClone(t *testing.T) {
	base := &http.Client{
		Transport: &http.Transport{
			ForceAttemptHTTP2: true,
			TLSClientConfig:   &tls.Config{NextProtos: []string{"h2", "http/1.1"}},
		},
		Timeout: 42 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	got := videoProxyHTTP1Client(base)

	tr, ok := got.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("返回的 Transport 类型不对: %T", got.Transport)
	}
	if tr.ForceAttemptHTTP2 {
		t.Fatal("取片客户端不应再尝试 HTTP/2，否则所有 Range 会挤在一条 TCP 上")
	}
	if tr.TLSNextProto == nil || len(tr.TLSNextProto) != 0 {
		t.Fatalf("必须用空 TLSNextProto 显式关掉 h2 协商，实际 %v", tr.TLSNextProto)
	}
	if tr.TLSClientConfig != nil {
		for _, proto := range tr.TLSClientConfig.NextProtos {
			if proto == "h2" {
				t.Fatal("ALPN 里还留着 h2：握手会协商 h2，而客户端已没有 h2 实现")
			}
		}
	}
	if got.Timeout != base.Timeout {
		t.Errorf("超时应原样保留，got %v want %v", got.Timeout, base.Timeout)
	}
	if got.CheckRedirect == nil {
		t.Error("CheckRedirect 必须保留（SSRF 校验在里面）")
	}

	baseTr := base.Transport.(*http.Transport)
	if !baseTr.ForceAttemptHTTP2 {
		t.Fatal("原 client 的 Transport 被就地改坏了，会影响其它调用方")
	}
	if baseTr == tr {
		t.Fatal("必须返回新的 Transport（新连接池），不能复用共享连接池")
	}
	if baseTr.TLSClientConfig != nil {
		foundH2 := false
		for _, proto := range baseTr.TLSClientConfig.NextProtos {
			if proto == "h2" {
				foundH2 = true
			}
		}
		if !foundH2 {
			t.Fatal("原 client 的 TLS 配置被就地改坏了（NextProtos 被摘掉）")
		}
	}
	if tr.MaxIdleConns != baseTr.MaxIdleConns || tr.MaxIdleConnsPerHost != baseTr.MaxIdleConnsPerHost {
		t.Errorf("连接池参数应原样克隆: got %d/%d want %d/%d",
			tr.MaxIdleConns, tr.MaxIdleConnsPerHost, baseTr.MaxIdleConns, baseTr.MaxIdleConnsPerHost)
	}
}

// TestVideoProxyHTTP1Client_SeparateConnectionsPerRequest 是行为级断言：
// 两个并发请求必须落在两条不同的 TCP 连接上（RemoteAddr 不同）。
//
// 这正是有赞上游限速场景需要的性质 —— 上游按**连接**限速约 13~16 KB/s，
// 所有 Range 共用一个 HTTP/2 连接时并发再多也只是一条连接的带宽。
func TestVideoProxyHTTP1Client_SeparateConnectionsPerRequest(t *testing.T) {
	addrs, protos := runConcurrentPair(t, true)
	if len(addrs) != 2 {
		t.Fatalf("两个并发请求应各占一条 TCP，实际连接数 %d（%v）", len(addrs), addrs)
	}
	for _, proto := range protos {
		if proto != "HTTP/1.1" {
			t.Fatalf("取片客户端必须协商 HTTP/1.1，实际 %q", proto)
		}
	}
}

// TestVideoProxyHTTP1Client_ControlHTTP2Multiplexes 是对照组：不关 h2 时
// 两个并发请求会复用同一条连接（这正是改造前的瓶颈）。
//
// 环境不支持 h2 时跳过 —— 这个用例只是夹逼证据，不承担产品契约。
func TestVideoProxyHTTP1Client_ControlHTTP2Multiplexes(t *testing.T) {
	addrs, protos := runConcurrentPair(t, false)
	for _, proto := range protos {
		if proto != "HTTP/2.0" {
			t.Skipf("测试环境未协商 HTTP/2（%q），跳过对照断言", proto)
		}
	}
	if len(addrs) != 1 {
		t.Fatalf("HTTP/2 下两个并发请求应复用一个连接，实际 %d（%v）", len(addrs), addrs)
	}
}

// runConcurrentPair 起一个开启 HTTP/2 的 TLS 测试服务，让两个请求同时在途，
// 返回观察到的客户端来源地址与协议版本。
func runConcurrentPair(t *testing.T, forceHTTP1 bool) (map[string]bool, []string) {
	t.Helper()

	var mu sync.Mutex
	addrs := make(map[string]bool)
	protos := make([]string, 0, 2)
	// 两个请求都到齐后才回包，保证它们在同一时间段内并发占用连接。
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		addrs[r.RemoteAddr] = true
		protos = append(protos, r.Proto)
		mu.Unlock()
		arrived <- struct{}{}
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("video-bytes"))
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	baseTransport := &http.Transport{
		ForceAttemptHTTP2: true,
		TLSClientConfig:   server.Client().Transport.(*http.Transport).TLSClientConfig,
	}
	var client *http.Client
	if forceHTTP1 {
		client = videoProxyHTTP1Client(&http.Client{Transport: baseTransport})
	} else {
		client = &http.Client{Transport: baseTransport}
	}

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := client.Get(server.URL + "/content")
			if err != nil {
				t.Errorf("请求失败: %v", err)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("状态码 %d", resp.StatusCode)
			}
		}()
	}

	for i := 0; i < 2; i++ {
		select {
		case <-arrived:
		case <-time.After(10 * time.Second):
			close(release)
			t.Fatalf("超时：两个请求没有都到达服务端（可能是串行发出的）")
		}
	}
	close(release)
	wg.Wait()

	// 拷贝一份，避免与测试 goroutine 竞争（此时请求已结束，仅作稳妥）。
	mu.Lock()
	defer mu.Unlock()
	return addrs, protos
}

// TestVideoProxyFetchClient_KillSwitch 确认回滚开关有效：
// 默认用 HTTP/1.1 取片；显式关掉时原样返回 service 层 client（旧行为）。
func TestVideoProxyFetchClient_KillSwitch(t *testing.T) {
	base := &http.Client{Transport: &http.Transport{ForceAttemptHTTP2: true}}

	t.Setenv(videoProxyHTTP1FetchEnv, "")
	got := videoProxyFetchClient(base)
	if got == base {
		t.Fatal("默认应返回改造过的客户端（HTTP/1.1 取片）")
	}
	if tr := got.Transport.(*http.Transport); tr.ForceAttemptHTTP2 {
		t.Fatal("默认取片客户端不应启用 HTTP/2")
	}

	t.Setenv(videoProxyHTTP1FetchEnv, "0")
	if got := videoProxyFetchClient(base); got.Transport != base.Transport {
		t.Fatal("关闭开关后不应替换 Transport（否则回滚语义不成立）")
	}
	for _, value := range []string{"false", "OFF", " off "} {
		t.Setenv(videoProxyHTTP1FetchEnv, value)
		if got := videoProxyFetchClient(base); got.Transport != base.Transport {
			t.Fatalf("env=%q 应视为关闭", value)
		}
	}

	// 两个开关都关 → 原样返回同一个 client（等价改造前的实现）。
	t.Setenv(videoProxyHTTP1FetchEnv, "0")
	t.Setenv(videoProxyRelayRedirectEnv, "0")
	if got := videoProxyFetchClient(base); got != base {
		t.Fatal("两个开关都关时应原样返回 base client")
	}
}

// TestVideoProxyFetchClient_StillRelaysCrossHostRedirect 保证叠加 h1 改造后
// 跨主机 302 仍然透传（不能被 h1 客户端跟随掉，否则字节又走本机出口）。
func TestVideoProxyFetchClient_StillRelaysCrossHostRedirect(t *testing.T) {
	cdnHits := 0
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer cdn.Close()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", cdn.URL+"/x.mp4")
		w.WriteHeader(http.StatusFound)
	}))
	defer upstream.Close()

	client := videoProxyFetchClient(&http.Client{})
	resp, err := client.Get(upstream.URL + "/content")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("跨主机 302 应原样返回，实际 %d", resp.StatusCode)
	}
	if cdnHits != 0 {
		t.Fatalf("跨主机重定向被跟随了（CDN 命中 %d 次）", cdnHits)
	}
}

// 防止有人把开关常量改错（拼写错误会让 kill switch 失效）。
func TestVideoProxyHTTP1FetchEnvExplicitOffValues(t *testing.T) {
	cases := map[string]bool{
		"":      true,
		"1":     true,
		"true":  true,
		"yes":   true,
		"0":     false,
		"false": false,
		"off":   false,
		"no":    false,
		"FALSE": false,
	}
	for value, want := range cases {
		t.Setenv(videoProxyHTTP1FetchEnv, value)
		if got := videoProxyHTTP1FetchEnabled(); got != want {
			t.Errorf("env=%q: got %v want %v", value, got, want)
		}
	}
}
