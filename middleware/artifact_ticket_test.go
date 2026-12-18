package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

const testArtifactTicketKey = "test-artifact-ticket-key-0123456789abcdef"

func newArtifactTicketEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(ArtifactTicketAuth())
	engine.GET("/api/internal/videos/:task_id/artifact", func(c *gin.Context) {
		c.String(http.StatusOK, "reached")
	})
	return engine
}

func callArtifactTicket(t *testing.T, key string, setHeader bool) (int, string) {
	t.Helper()
	request := httptest.NewRequest("GET", "/api/internal/videos/task_x/artifact", nil)
	if setHeader {
		request.Header.Set(ArtifactTicketKeyHeader, key)
	}
	response := httptest.NewRecorder()
	newArtifactTicketEngine().ServeHTTP(response, request)
	return response.Code, response.Body.String()
}

// 未配置密钥 = 接口不存在（404），不暴露「这里有个受保护接口」。
func TestArtifactTicketAuthReturns404WhenTokenNotConfigured(t *testing.T) {
	t.Setenv(ArtifactTicketTokenEnv, "")
	code, body := callArtifactTicket(t, testArtifactTicketKey, true)
	if code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body=%s)", code, body)
	}
	if body == "reached" {
		t.Fatal("downstream handler was reached with no token configured")
	}
}

func TestArtifactTicketAuthRejectsMissingHeader(t *testing.T) {
	t.Setenv(ArtifactTicketTokenEnv, testArtifactTicketKey)
	code, body := callArtifactTicket(t, "", false)
	if code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body=%s)", code, body)
	}
	if body == "reached" {
		t.Fatal("downstream handler was reached without header")
	}
}

func TestArtifactTicketAuthRejectsWrongKey(t *testing.T) {
	t.Setenv(ArtifactTicketTokenEnv, testArtifactTicketKey)
	for _, wrong := range []string{
		"wrong",
		testArtifactTicketKey + "x",
		testArtifactTicketKey[:len(testArtifactTicketKey)-1],
	} {
		code, body := callArtifactTicket(t, wrong, true)
		if code != http.StatusUnauthorized {
			t.Fatalf("key %q: status = %d, want 401 (body=%s)", wrong, code, body)
		}
		if body == "reached" {
			t.Fatalf("key %q: downstream handler was reached", wrong)
		}
	}
}

func TestArtifactTicketAuthAcceptsCorrectKey(t *testing.T) {
	t.Setenv(ArtifactTicketTokenEnv, testArtifactTicketKey)
	code, body := callArtifactTicket(t, testArtifactTicketKey, true)
	if code != http.StatusOK || body != "reached" {
		t.Fatalf("status = %d body = %q, want 200/reached", code, body)
	}
}

func TestArtifactTicketAuthTrimsWhitespace(t *testing.T) {
	t.Setenv(ArtifactTicketTokenEnv, "  "+testArtifactTicketKey+"\n")
	code, body := callArtifactTicket(t, "\t"+testArtifactTicketKey+"  ", true)
	if code != http.StatusOK || body != "reached" {
		t.Fatalf("status = %d body = %q, want 200/reached after trim", code, body)
	}
}
