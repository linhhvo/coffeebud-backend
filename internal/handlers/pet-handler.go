package handlers

import (
	"coffee-bud/internal/middleware"
	"coffee-bud/internal/models"
	"coffee-bud/internal/repositories"
	"coffee-bud/internal/utils"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// maxAvatarBytes caps the avatar the API will proxy from storage.
const maxAvatarBytes = 1 << 20

func GetPetAvatarByDevice(db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		deviceId := c.Param("deviceId")
		mood := c.Param("mood")

		avatarUrl, err := repositories.GetPetAvatarByDevice(ctx, db, deviceId, mood)
		if err != nil {
			if errors.Is(err, repositories.ErrNoPet) {
				c.Status(404)
				c.Error(err)
				return
			}
			if err.Error() == "invalid mood" {
				c.Status(http.StatusBadRequest)
				c.Error(err)
				return
			}
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error getting %s avatar url from database: %v", mood, err))
			return
		}

		client := http.Client{Timeout: 10 * time.Second}
		res, err := client.Get(avatarUrl)
		if err != nil {
			c.Status(http.StatusServiceUnavailable)
			c.Error(fmt.Errorf("error getting avatar from storage: %v", err))
			return
		}
		defer res.Body.Close()

		if res.StatusCode != http.StatusOK {
			c.Status(http.StatusServiceUnavailable)
			c.Error(fmt.Errorf("error getting avatar from storage: status %d", res.StatusCode))
			return
		}

		reader := io.LimitReader(res.Body, maxAvatarBytes+1)
		body, err := io.ReadAll(reader)
		if err != nil {
			c.Status(http.StatusServiceUnavailable)
			c.Error(fmt.Errorf("error reading avatar from storage: %v", err))
			return
		}
		if len(body) > maxAvatarBytes {
			c.Status(http.StatusBadGateway)
			c.Error(errors.New("avatar exceeds size limit"))
			return
		}

		// always serve a fixed type: the stored object's Content-Type is uploader-controlled
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, "image/bmp", body)
	}
}

func UpdatePetAvatarsHandler(db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		var pet models.PetState

		if err := c.ShouldBindJSON(&pet); err != nil {
			c.Status(http.StatusBadRequest)
			c.Error(err)
			return
		}

		base := utils.AssetBaseURL()
		for _, u := range []string{pet.HappyAvatarUrl, pet.NeutralAvatarUrl, pet.SadAvatarUrl} {
			if base == "" || !strings.HasPrefix(u, base) {
				c.Status(http.StatusBadRequest)
				c.Error(errors.New("invalid avatar url"))
				return
			}
		}

		userId, exists := c.Get("userId")
		if !exists {
			c.Status(http.StatusUnauthorized)
			c.Error(errors.New("invalid user"))
			return
		}

		pet.UserId = userId.(uuid.UUID)

		err := repositories.UpdatePetAvatars(ctx, db, pet)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error updating pet avatars: %v", err))
			return
		}

		middleware.SuccessResponse(c, 200, nil)
	}
}

func GetPetAvatars(db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		userId, exists := c.Get("userId")
		if !exists {
			c.Status(http.StatusUnauthorized)
			c.Error(errors.New("invalid user"))
			return
		}

		pet, err := repositories.GetPetAvatars(ctx, db, userId.(uuid.UUID))
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error getting avatar urls: %v", err))
			return
		}

		middleware.SuccessResponse(c, 200, pet)
	}
}
