package middleware

import (
	"coffee-bud/internal/session"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
)

func Authenticate(store *session.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenStr, err := c.Cookie(store.CookieName)
		if err != nil {
			c.Status(http.StatusUnauthorized)
			c.Error(fmt.Errorf("missing cookie %s", store.CookieName))
			c.Abort()
			return
		}

		claims, err := store.VerifyToken(tokenStr)
		if err != nil {
			c.Status(http.StatusUnauthorized)
			c.Error(errors.New("invalid token"))
			c.Abort()
			return
		}

		err = store.IsSessionValid(tokenStr)
		if err != nil {
			c.Status(http.StatusUnauthorized)
			c.Error(err)
			c.Abort()
			return
		}

		c.Set("userId", claims.UserId)
		c.Next()
	}
}
