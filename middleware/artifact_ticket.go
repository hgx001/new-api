package middleware

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

// ArtifactTicketKeyHeader 是内部下游（ArcReel）携带票据接口密钥的请求头。
//
// 为什么用环境变量而不是 options 表：调用方只有自家服务端，密钥不该通过
// 管理后台暴露或轮换；容器重建时随 env 注入即可。与 X-Maintenance-Key
// （面向客户端安装包、必须可自助轮换）的取舍不同。
const ArtifactTicketKeyHeader = "X-Artifact-Ticket-Key"

// ArtifactTicketTokenEnv 是票据接口的共享密钥环境变量名。
const ArtifactTicketTokenEnv = "ARTIFACT_TICKET_TOKEN"

// ArtifactTicketAuth 校验内部票据接口的共享密钥。
//
// 语义与 VideoRouteMaintenanceAuth 保持一致：
//   - 没配密钥 → 返回 404（而不是 403），不暴露「这里有个受保护接口」；
//   - 密钥错误 → 401；
//   - 常量时间比较，避免按字节计时猜密钥。
func ArtifactTicketAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		expected := strings.TrimSpace(os.Getenv(ArtifactTicketTokenEnv))
		if expected == "" {
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "not found",
			})
			c.Abort()
			return
		}
		provided := strings.TrimSpace(c.GetHeader(ArtifactTicketKeyHeader))
		if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "invalid artifact ticket key",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
