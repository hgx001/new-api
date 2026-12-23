package apoul

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestBuildRequestURLUsesApoulWorkflowByAction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{baseURL: "https://apoul.com"}
	cases := []struct {
		action string
		want   string
	}{
		{"textGenerate", "https://apoul.com/v1/w3.0-spicy/text-to-video"},
		{"generate", "https://apoul.com/v1/w3.0-spicy/image-to-video"},
		{"firstTailGenerate", "https://apoul.com/v1/w3.0-spicy/image-to-video"},
		{"referenceGenerate", "https://apoul.com/v1/w3.0-spicy/reference-to-video"},
	}
	for _, item := range cases {
		t.Run(item.action, func(t *testing.T) {
			info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{Action: item.action}}
			got, err := adaptor.BuildRequestURL(info)
			require.NoError(t, err)
			require.Equal(t, item.want, got)
		})
	}
}

func TestParseTaskResultReadsApoulOutputAsset(t *testing.T) {
	adaptor := &TaskAdaptor{}
	result, err := adaptor.ParseTaskResult([]byte(`{
		"id":"task_123",
		"status":"succeeded",
		"output":{"assets":[{"type":"video","url":"https://cdn.example/video.mp4"}]}
	}`))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusSuccess, result.Status)
	require.Equal(t, "https://cdn.example/video.mp4", result.Url)
	require.Equal(t, "100%", result.Progress)
}

func TestParseTaskResultKeepsPendingAndFailureStates(t *testing.T) {
	adaptor := &TaskAdaptor{}
	pending, err := adaptor.ParseTaskResult([]byte(`{"status":"processing"}`))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusInProgress, pending.Status)
	require.Equal(t, "30%", pending.Progress)

	failed, err := adaptor.ParseTaskResult([]byte(`{"status":"failed","error":{"code":"quota_exceeded","message":"balance is insufficient"}}`))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusFailure, failed.Status)
	require.Equal(t, "balance is insufficient", failed.Reason)
}

func TestValidateAndEstimateApoulVideoRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := `{"model":"w3.0-spicy","prompt":"a cat walking","duration":5,"resolution":"720p","ratio":"9:16"}`
	req := httptest.NewRequest("POST", "/v1/videos", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req
	info := &relaycommon.RelayInfo{OriginModelName: ModelName, TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
	adaptor := &TaskAdaptor{}
	require.Nil(t, adaptor.ValidateRequestAndSetAction(ctx, info))
	billing := adaptor.EstimateBilling(ctx, info)
	require.Equal(t, 5.0, billing["seconds"])
	require.Equal(t, 2.0, billing["size"])
}
