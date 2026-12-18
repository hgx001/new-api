package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
)

func artifactTestChannel(channelType int, baseURL string) *model.Channel {
	base := baseURL
	return &model.Channel{Type: channelType, Key: "test-channel-key", BaseURL: &base}
}

func artifactTestTask(resultURL string, data json.RawMessage) *model.Task {
	return &model.Task{
		TaskID:      "task_x",
		Status:      model.TaskStatusSuccess,
		ChannelId:   1,
		PrivateData: model.TaskPrivateData{ResultURL: resultURL},
		Data:        data,
	}
}

// 公网 http(s) 直链可以下发。
func TestResolveStoredOrCOSURLAcceptsDirectURL(t *testing.T) {
	got, err := resolveStoredOrCOSURL(context.Background(), "https://cdn.example.com/a.mp4?sign=1")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "https://cdn.example.com/a.mp4?sign=1" {
		t.Fatalf("url = %q", got)
	}
}

// 站内代理路径（/v1/videos/{id}/content）需要渠道密钥，不能当票据下发。
func TestResolveStoredOrCOSURLRejectsSelfProxyPath(t *testing.T) {
	_, err := resolveStoredOrCOSURL(context.Background(), "https://api.youzan666.vip/v1/videos/abc/content")
	if !errors.Is(err, errArtifactNotTicketable) {
		t.Fatalf("err = %v, want errArtifactNotTicketable", err)
	}
}

func TestResolveStoredOrCOSURLRejectsRelativePath(t *testing.T) {
	for _, raw := range []string{"", "  ", "/v1/videos/abc/content", "data:video/mp4;base64,xxx"} {
		if _, err := resolveStoredOrCOSURL(context.Background(), raw); !errors.Is(err, errArtifactNotTicketable) {
			t.Fatalf("raw %q: err = %v, want errArtifactNotTicketable", raw, err)
		}
	}
}

// wan3 官网直链自带签名，直接下发。
func TestResolveTicketArtifactURLWan3UsesStoredURL(t *testing.T) {
	task := artifactTestTask("https://oss.example.com/result.mp4?Expires=1", nil)
	channel := artifactTestChannel(constant.ChannelTypeWan3, "https://dashscope.example.com")

	got, err := resolveTicketArtifactURL(context.Background(), task, channel)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "https://oss.example.com/result.mp4?Expires=1" {
		t.Fatalf("url = %q", got)
	}
}

// 需要渠道密钥的渠道（二春）不能签票据，下游应回退 /content。
func TestResolveTicketArtifactURLRejectsCredentialChannel(t *testing.T) {
	task := artifactTestTask("", nil)
	channel := artifactTestChannel(constant.ChannelTypeErchun, "https://erchun.example.com")

	if _, err := resolveTicketArtifactURL(context.Background(), task, channel); !errors.Is(err, errArtifactNotTicketable) {
		t.Fatalf("err = %v, want errArtifactNotTicketable", err)
	}
}

// 有赞回包里已带第三方 CDN 直链（seedance-2.5-kivo 等）时直接下发，不用回查。
func TestResolveTicketArtifactURLYouzanUsesDirectArtifact(t *testing.T) {
	data := json.RawMessage(`{"video_url":"https://cdn.example.com/kivo.mp4"}`)
	task := artifactTestTask("", data)
	channel := artifactTestChannel(constant.ChannelTypeYouzanWan3, "https://api.youzan666.vip")

	got, err := resolveTicketArtifactURL(context.Background(), task, channel)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "https://cdn.example.com/kivo.mp4" {
		t.Fatalf("url = %q", got)
	}
}

// OpenAI 兼容渠道没带回包直链（只有需要密钥的 /content）→ 不可下发。
// 注意：这里用无网络分支，避免单测打到真实上游。
func TestResolveTicketArtifactURLRejectsContentOnlyChannel(t *testing.T) {
	task := artifactTestTask("", nil)
	channel := artifactTestChannel(constant.ChannelTypeMegaAI, "https://megaai.example.com")

	if _, err := resolveTicketArtifactURL(context.Background(), task, channel); !errors.Is(err, errArtifactNotTicketable) {
		t.Fatalf("err = %v, want errArtifactNotTicketable", err)
	}
}

// 有赞「已完成但产物还在 transferring」是可等待状态：必须回 errArtifactPending
// （handler 再映射成 409 artifact_transferring），不能归成 proxy_only 让下游立刻
// 落到慢代理 —— 那正是本次要消掉的尾部。
func TestResolveTicketArtifactURLYouzanTransferringIsPending(t *testing.T) {
	initHTTPClient(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":          "completed",
			"delivery_status": "transferring",
			"progress":        100,
		})
	}))
	defer srv.Close()

	task := newYouzanTask("task_tr_ticket", `{"status":"completed","delivery_status":"transferring"}`, "happywan-prime")
	channel := artifactTestChannel(constant.ChannelTypeYouzanWan3, srv.URL)

	if _, err := resolveTicketArtifactURL(context.Background(), task, channel); !errors.Is(err, errArtifactPending) {
		t.Fatalf("err = %v, want errArtifactPending", err)
	}
}

// Gemini 的文件地址必须带 x-goog-api-key 才能取；下发等于交密钥或必然 403 → 走代理。
func TestResolveTicketArtifactURLRejectsGemini(t *testing.T) {
	task := artifactTestTask("https://generativelanguage.googleapis.com/v1beta/files/abc", nil)
	channel := artifactTestChannel(constant.ChannelTypeGemini, "https://generativelanguage.googleapis.com")

	if _, err := resolveTicketArtifactURL(context.Background(), task, channel); !errors.Is(err, errArtifactNotTicketable) {
		t.Fatalf("err = %v, want errArtifactNotTicketable", err)
	}
}
