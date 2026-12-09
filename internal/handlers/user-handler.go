package handlers

import (
	"coffee-bud/internal/middleware"
	"coffee-bud/internal/models"
	"coffee-bud/internal/repositories"
	"coffee-bud/internal/session"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

func RegisterUserHandler(db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		var json models.User

		if err := c.ShouldBindJSON(&json); err != nil {
			c.Status(http.StatusBadRequest)
			c.Error(err)
			return
		}

		// binding counts runes, bcrypt's 72 limit is bytes
		if len(json.Password) > 72 {
			c.Status(http.StatusBadRequest)
			c.Error(errors.New("password must be at most 72 bytes"))
			return
		}

		if json.Timezone == "" {
			json.Timezone = "UTC"
		} else if _, err := time.LoadLocation(json.Timezone); err != nil {
			c.Status(http.StatusBadRequest)
			c.Error(errors.New("invalid timezone"))
			return
		}

		passwordHash, err := bcrypt.GenerateFromPassword(
			[]byte(json.Password),
			bcrypt.DefaultCost,
		)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		json.Password = string(passwordHash)

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error starting transaction: %v", err))
			return
		}
		defer tx.Rollback()

		newUser, err := repositories.AddUser(ctx, tx, json)
		if err != nil {
			if strings.Contains(err.Error(), "duplicate") {
				c.Status(http.StatusConflict)
				c.Error(err)
				return
			}
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		if err := repositories.AddDefaultConfig(ctx, tx, newUser.UserId, json.Timezone); err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(
				fmt.Errorf("error adding default habit rules: %v", err.Error()),
			)
			return
		}

		if err := repositories.AddDefaultPet(ctx, tx, newUser.UserId); err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error adding a default pet: %v", err.Error()))
			return
		}

		if err := tx.Commit(); err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error committing registration: %v", err))
			return
		}

		middleware.SuccessResponse(c, 201, newUser)
	}
}

func UserLogInHandler(db *sql.DB, store *session.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		var json models.User

		if err := c.ShouldBindJSON(&json); err != nil {
			c.Status(http.StatusBadRequest)
			c.Error(err)
			return
		}

		user, err := repositories.GetUser(ctx, db, json)
		if err != nil {
			if errors.Is(err, repositories.ErrNoUser) {
				c.Status(http.StatusUnauthorized)
				c.Error(errors.New("invalid credentials"))
				return
			}
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		err = bcrypt.CompareHashAndPassword(
			[]byte(user.Password),
			[]byte(json.Password),
		)
		if err != nil {
			c.Status(http.StatusUnauthorized)
			c.Error(errors.New("invalid credentials"))
			return
		}

		err = store.SetCookie(c, user.UserId)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("failed to set cookie -- %v", err.Error()))
			return
		}

		middleware.SuccessResponse(c, http.StatusOK, user.Username)
	}
}

func UserLogOutHandler(store *session.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, _ := c.Cookie(store.CookieName)
		store.ClearSessions(c, token)
		middleware.SuccessResponse(c, http.StatusOK, nil)
	}
}

func ValidateUserHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		middleware.SuccessResponse(c, http.StatusOK, gin.H{"authenticated": true})
	}
}
