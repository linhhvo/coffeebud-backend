package middleware

import (
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
)

// OriginCheck rejects mutating cross-origin requests. Clients that send no
// Origin (physical devices, curl) are unaffected.
func OriginCheck() gin.HandlerFunc {
	allowed := os.Getenv("ALLOWED_ORIGIN")
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodGet {
			if origin := c.GetHeader("Origin"); origin != "" && origin != allowed {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}
		c.Next()
	}
}
