package session

import (
	"errors"
	"net/http"
	"os"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Store keeps one app instance's sessions in memory. Each router gets its own
// store, so a restart (a new router) invalidates old cookies without touching
// sessions held by another instance.
type Store struct {
	CookieName string
	secret     []byte
	mu         sync.RWMutex
	sessions   map[string]uuid.UUID
}

func NewStore() *Store {
	name := os.Getenv("COOKIE_NAME")
	if name == "" {
		name = "coffeebud_session"
	}
	return &Store{
		CookieName: name,
		secret:     []byte(os.Getenv("JWT_SECRET")),
		sessions:   make(map[string]uuid.UUID),
	}
}

func (s *Store) SetCookie(c *gin.Context, userId uuid.UUID) error {
	newToken, err := s.IssueNewToken(userId)
	if err != nil {
		return err
	}

	jwtCookie := http.Cookie{
		Name:        s.CookieName,
		Value:       newToken,
		Path:        "/",
		Secure:      true,
		HttpOnly:    true,
		SameSite:    http.SameSiteNoneMode,
		Partitioned: true,
		MaxAge:      60 * 60 * 24 * 7,
	}

	c.SetCookieData(&jwtCookie)
	s.mu.Lock()
	s.sessions[newToken] = userId
	s.mu.Unlock()
	return nil
}

func (s *Store) IsSessionValid(tokenStr string) error {
	s.mu.RLock()
	_, exists := s.sessions[tokenStr]
	s.mu.RUnlock()
	if !exists {
		return errors.New("no saved token")
	}
	return nil
}

func (s *Store) ClearSessions(c *gin.Context, tokenId string) {
	emptyCookie := http.Cookie{
		Name:        s.CookieName,
		Value:       "",
		Path:        "/",
		Secure:      true,
		HttpOnly:    true,
		SameSite:    http.SameSiteNoneMode,
		MaxAge:      -1,
		Partitioned: true,
	}

	c.SetCookieData(&emptyCookie)
	s.mu.Lock()
	delete(s.sessions, tokenId)
	s.mu.Unlock()
}
