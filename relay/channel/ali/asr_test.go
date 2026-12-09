package ali

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func asrTestContext(t *testing.T, fileName string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	file, err := w.CreateFormFile("file", fileName)
	require.NoError(t, err)
	_, err = file.Write([]byte("sample-audio"))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", &body)
	c.Request.Header.Set("Content-Type", w.FormDataContentType())
	return c, rec
}

func TestASRRequestsUseModelSpecificProtocol(t *testing.T) {
	for _, tc := range []struct{ model, contentKey string }{{qwenAudio31ASR, "input_audio"}, {qwen3ASR, "audio"}} {
		t.Run(tc.model, func(t *testing.T) {
			c, _ := asrTestContext(t, "test.wav")
			body, err := buildASRRequest(c, dto.AudioRequest{Model: tc.model})
			require.NoError(t, err)
			data, err := io.ReadAll(body)
			require.NoError(t, err)
			var req struct {
				Model string `json:"model"`
				Input struct {
					Messages []struct {
						Role    string           `json:"role"`
						Content []map[string]any `json:"content"`
					} `json:"messages"`
				} `json:"input"`
			}
			require.NoError(t, common.Unmarshal(data, &req))
			assert.Equal(t, tc.model, req.Model)
			require.Len(t, req.Input.Messages, 1)
			assert.Equal(t, "user", req.Input.Messages[0].Role)
			require.Len(t, req.Input.Messages[0].Content, 1)
			assert.Contains(t, req.Input.Messages[0].Content[0], tc.contentKey)
		})
	}
}

func TestASRUsesNativeURLAndJSON(t *testing.T) {
	c, _ := asrTestContext(t, "test.wav")
	info := &relaycommon.RelayInfo{RelayMode: constant.RelayModeAudioTranscription, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://example.invalid", ApiKey: "test-key"}}
	a := &Adaptor{}
	url, err := a.GetRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "https://example.invalid/api/v1/services/aigc/multimodal-generation/generation", url)
	headers := make(http.Header)
	require.NoError(t, a.SetupRequestHeader(c, &headers, info))
	assert.Equal(t, "application/json", headers.Get("Content-Type"))
	assert.Equal(t, "disable", headers.Get("X-DashScope-SSE"))
}

func TestASRRejectsUnsupportedInputs(t *testing.T) {
	for _, tc := range []struct{ model, file, format string }{
		{"unknown", "test.wav", ""}, {qwen3ASR, "test.xyz", ""}, {qwen3ASR, "test.wav", "srt"},
	} {
		c, _ := asrTestContext(t, tc.file)
		_, err := buildASRRequest(c, dto.AudioRequest{Model: tc.model, ResponseFormat: tc.format})
		require.Error(t, err)
	}
	c, _ := asrTestContext(t, "test.wav")
	_, err := buildASRRequest(c, dto.AudioRequest{Model: qwen3ASR, StreamFormat: "sse"})
	require.Error(t, err)
}

func TestASRPreservesLanguageAndContext(t *testing.T) {
	for _, model := range []string{qwenAudio31ASR, qwen3ASR} {
		t.Run(model, func(t *testing.T) {
			var raw bytes.Buffer
			w := multipart.NewWriter(&raw)
			file, err := w.CreateFormFile("file", "sample.wav")
			require.NoError(t, err)
			_, err = file.Write([]byte("sample"))
			require.NoError(t, err)
			require.NoError(t, w.WriteField("language", "zh"))
			require.NoError(t, w.WriteField("prompt", "项目名称"))
			require.NoError(t, w.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", &raw)
			c.Request.Header.Set("Content-Type", w.FormDataContentType())
			body, err := buildASRRequest(c, dto.AudioRequest{Model: model})
			require.NoError(t, err)
			data, err := io.ReadAll(body)
			require.NoError(t, err)
			assert.Contains(t, string(data), "项目名称")
			assert.Contains(t, string(data), `"zh"`)
		})
	}
}

func TestASRUsageAndResponses(t *testing.T) {
	for _, tc := range []struct {
		model, payload, format, text string
		input, output                int
	}{
		{qwenAudio31ASR, `{"output":{"text":"你好"},"usage":{"input_tokens":78,"output_tokens":16}}`, "json", "你好", 78, 16},
		{qwen3ASR, `{"output":{"choices":[{"message":{"content":[{"text":"你好"}]}}]},"usage":{"seconds":6,"input_tokens":155,"output_tokens":25}}`, "text", "你好", 100, 0},
	} {
		t.Run(tc.model, func(t *testing.T) {
			c, rec := asrTestContext(t, "test.wav")
			resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewBufferString(tc.payload))}
			info := &relaycommon.RelayInfo{RelayMode: constant.RelayModeAudioTranscription, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: tc.model}, Request: &dto.AudioRequest{ResponseFormat: tc.format}}
			usage, err := handleASRResponse(c, resp, info)
			require.NoError(t, err)
			assert.Equal(t, tc.input, usage.PromptTokens)
			assert.Equal(t, tc.output, usage.CompletionTokens)
			assert.Contains(t, rec.Body.String(), tc.text)
		})
	}
}

func TestASRRejectsMissingBillingUsage(t *testing.T) {
	for _, model := range []string{qwenAudio31ASR, qwen3ASR} {
		c, _ := asrTestContext(t, "test.wav")
		resp := &http.Response{Body: io.NopCloser(bytes.NewBufferString(`{"output":{"text":"ok"}}`))}
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: model}}
		_, err := handleASRResponse(c, resp, info)
		require.Error(t, err)
	}
}
