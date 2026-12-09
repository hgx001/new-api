package ali

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

// 公开名 qwen3-asr-flash 经渠道 model_mapping 指向上游 qwen-audio-3.1-asr-flash
// （2026-12-09 用户决定，原 qwen-audio-3.1-asr-flash 公开名退役）。因此
// request.Model（= 上游名）决定请求结构与响应解析，公开名只决定计费。
const (
	qwenAudio31ASR = "qwen-audio-3.1-asr-flash"
	qwen3ASR       = "qwen3-asr-flash"
)

// buildASRRequest translates the OpenAI multipart transcription endpoint to
// the two distinct DashScope request formats. Only documented formats are sent.
func buildASRRequest(c *gin.Context, request dto.AudioRequest) (io.Reader, error) {
	if request.Model != qwenAudio31ASR && request.Model != qwen3ASR {
		return nil, fmt.Errorf("unsupported transcription model")
	}
	if request.StreamFormat != "" {
		return nil, fmt.Errorf("streaming transcription is not supported")
	}
	format := strings.ToLower(strings.TrimSpace(request.ResponseFormat))
	if format != "" && format != "json" && format != "text" {
		return nil, fmt.Errorf("unsupported response_format")
	}
	form, err := common.ParseMultipartFormReusable(c)
	if err != nil {
		return nil, fmt.Errorf("invalid audio form: %w", err)
	}
	files := form.File["file"]
	if len(files) != 1 {
		return nil, fmt.Errorf("exactly one audio file is required")
	}
	firstValue := func(name string) string {
		if values := form.Value[name]; len(values) > 0 {
			return strings.TrimSpace(values[0])
		}
		return ""
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(files[0].Filename)), ".")
	allowed := map[string]string{"wav": "audio/wav", "mp3": "audio/mpeg", "aac": "audio/aac", "flac": "audio/flac", "ogg": "audio/ogg", "opus": "audio/opus", "webm": "audio/webm"}
	if request.Model == qwenAudio31ASR {
		allowed["m4a"] = "audio/mp4"
	} else {
		allowed["aiff"] = "audio/aiff"
	}
	mimeType, ok := allowed[ext]
	if !ok {
		return nil, fmt.Errorf("unsupported audio file format")
	}
	file, err := files[0].Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 10 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > limit {
		return nil, fmt.Errorf("audio file must be between 1 byte and 10 MB")
	}
	audio := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
	var content any
	var parameters any
	if request.Model == qwenAudio31ASR {
		parts := []any{}
		if prompt := firstValue("prompt"); prompt != "" {
			parts = append(parts, map[string]any{"type": "input_text", "text": prompt})
		}
		content = append(parts, map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": audio}})
		params := map[string]any{"format": ext}
		if language := firstValue("language"); language != "" {
			params["language_hints"] = []string{language}
		}
		parameters = params
	} else {
		content = []any{map[string]any{"audio": audio}}
		options := map[string]any{"enable_itn": false}
		if language := firstValue("language"); language != "" {
			options["language"] = language
		}
		parameters = map[string]any{"asr_options": options}
	}
	messages := []any{}
	if request.Model == qwen3ASR {
		if prompt := firstValue("prompt"); prompt != "" {
			messages = append(messages, map[string]any{"role": "system", "content": []any{map[string]any{"text": prompt}}})
		}
	}
	messages = append(messages, map[string]any{"role": "user", "content": content})
	body, err := common.Marshal(map[string]any{"model": request.Model, "input": map[string]any{"messages": messages}, "parameters": parameters})
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(body), nil
}

func handleASRResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (*dto.Usage, error) {
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var result struct {
		Output struct {
			Text    string `json:"text"`
			Choices []struct {
				Message struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		} `json:"output"`
		Usage struct {
			InputTokens  *int `json:"input_tokens"`
			OutputTokens *int `json:"output_tokens"`
			Seconds      int  `json:"seconds"`
		} `json:"usage"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := common.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("invalid transcription response: %w", err)
	}
	if result.Code != "" {
		return nil, fmt.Errorf("transcription upstream returned an error")
	}
	usage := &dto.Usage{}
	text := result.Output.Text
	switch info.UpstreamModelName {
	case qwenAudio31ASR:
		if result.Usage.InputTokens == nil || result.Usage.OutputTokens == nil || *result.Usage.InputTokens <= 0 || *result.Usage.OutputTokens < 0 {
			return nil, fmt.Errorf("missing transcription usage")
		}
		usage.PromptTokens, usage.CompletionTokens = *result.Usage.InputTokens, *result.Usage.OutputTokens
	case qwen3ASR:
		if result.Usage.Seconds <= 0 {
			return nil, fmt.Errorf("missing transcription duration")
		}
		usage.PromptTokens = int(math.Round(float64(result.Usage.Seconds) * 1000 / 60))
		for _, choice := range result.Output.Choices {
			for _, part := range choice.Message.Content {
				text += part.Text
			}
		}
	default:
		return nil, fmt.Errorf("unsupported transcription model")
	}
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	if request, ok := info.Request.(*dto.AudioRequest); ok && strings.EqualFold(request.ResponseFormat, "text") {
		c.String(http.StatusOK, "%s", text)
	} else {
		c.JSON(http.StatusOK, dto.AudioResponse{Text: text})
	}
	return usage, nil
}
