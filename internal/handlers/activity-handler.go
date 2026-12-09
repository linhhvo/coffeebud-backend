package handlers

import (
	"coffee-bud/internal/middleware"
	"coffee-bud/internal/repositories"
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func GetActivitiesByUserHandler(db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		userId, exists := c.Get("userId")
		if !exists {
			c.Status(http.StatusUnauthorized)
			c.Error(errors.New("invalid user"))
			return
		}

		activities, err := repositories.GetActivitiesByUser(
			ctx,
			db,
			userId.(uuid.UUID),
		)
		if err != nil {
			if errors.Is(err, repositories.ErrNoUser) {
				c.Status(http.StatusNotFound)
				c.Error(err)
				return
			}
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		middleware.SuccessResponse(c, http.StatusOK, activities)
	}
}
