package middleware

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func geminiTestContext(t *testing.T, target string) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest("GET", target, nil)
	c.Request = req
	return c
}

// Gemini 的 key 只认 x-goog-api-key header。?key= 会进 nginx access_log
// （明文 key 落盘），2026-12-05 起不再支持。
func TestGeminiAPIKeyReadsHeader(t *testing.T) {
	c := geminiTestContext(t, "/v1beta/models")
	c.Request.Header.Set("x-goog-api-key", "sk-header")
	assert.Equal(t, "sk-header", geminiAPIKey(c))
}

func TestGeminiAPIKeyIgnoresQuery(t *testing.T) {
	c := geminiTestContext(t, "/v1beta/models?key=sk-leaked")
	assert.Empty(t, geminiAPIKey(c), "query 里的 key 不能再被当作凭据")
}

func TestGeminiAPIKeyBlankHeaderIsEmpty(t *testing.T) {
	c := geminiTestContext(t, "/v1beta/models")
	c.Request.Header.Set("x-goog-api-key", "   ")
	assert.Empty(t, geminiAPIKey(c))
}

func TestGeminiAPIKeyTrimsHeader(t *testing.T) {
	c := geminiTestContext(t, "/v1/models/gemini-2.5-pro")
	c.Request.Header.Set("x-goog-api-key", " sk-padded ")
	assert.Equal(t, "sk-padded", geminiAPIKey(c))
}
