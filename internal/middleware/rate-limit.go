package middleware

import (
	"errors"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// RateLimit allows limit requests per second with a burst of burst per client IP.
// shortcut: the per-IP map is never pruned, move to an LRU/expiring cache if the
// set of client IPs can grow unbounded.
func RateLimit(limit rate.Limit, burst int) gin.HandlerFunc {
	var mutex sync.Mutex
	clients := make(map[string]*rate.Limiter)

	return func(c *gin.Context) {
		mutex.Lock()
		limiter, ok := clients[c.ClientIP()]
		if !ok {
			limiter = rate.NewLimiter(limit, burst)
			clients[c.ClientIP()] = limiter
		}
		mutex.Unlock()

		if !limiter.Allow() {
			c.Abort()
			c.Status(http.StatusTooManyRequests)
			c.Error(errors.New("too many requests"))
			return
		}

		c.Next()
	}
}
