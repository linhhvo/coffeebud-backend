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

		newUser, err := repositories.AddUser(ctx, db, json)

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

		err = repositories.AddDefaultConfig(ctx, db, newUser.UserId, json.Timezone)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(
				fmt.Errorf("error adding default habit rules: %v", err.Error()),
			)
			return
		}

		err = repositories.AddDefaultPet(ctx, db, newUser.UserId)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error adding a default pet: %v", err.Error()))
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
				c.Status(http.StatusNotFound)
				c.Error(err)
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
			c.Error(errors.New("invalid password"))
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

func ValidateUserHandler(store *session.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(store.CookieName)
		if err != nil || store.IsSessionValid(token) != nil {
			c.Status(http.StatusUnauthorized)
			c.Error(fmt.Errorf("user not authorized"))
			return
		}
		middleware.SuccessResponse(c, http.StatusOK, gin.H{"authenticated": true})
	}
}
