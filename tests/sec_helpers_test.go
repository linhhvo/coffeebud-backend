package tests

// Helpers shared by the SEC-* tests. Standard library only.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func b64url(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

// signedToken builds an HS256 JWT. The claim set is intentionally minimal: a
// server must verify the signature before trusting any of it.
func signedToken(secret string, claims map[string]any) string {
	header := b64url([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, _ := json.Marshal(claims)
	signing := header + "." + b64url(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + b64url(mac.Sum(nil))
}

func noneToken(claims map[string]any) string {
	header := b64url([]byte(`{"alg":"none","typ":"JWT"}`))
	payload, _ := json.Marshal(claims)
	return header + "." + b64url(payload) + "."
}

func forgeSignature(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "a.b.c"
	}
	return parts[0] + "." + parts[1] + ".AAAA"
}

func jwtPayload(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil
	}
	return claims
}

// sessionLifetime returns how long the cookie or its JWT claims stay valid.
func sessionLifetime(c *http.Cookie) time.Duration {
	if c.MaxAge > 0 {
		return time.Duration(c.MaxAge) * time.Second
	}
	if !c.Expires.IsZero() {
		return time.Until(c.Expires)
	}
	if claims := jwtPayload(c.Value); claims != nil {
		if exp, ok := claims["exp"].(float64); ok {
			return time.Until(time.Unix(int64(exp), 0))
		}
	}
	return 0
}

func assertNoSecret(t *testing.T, body []byte, secret string) {
	t.Helper()
	if strings.Contains(string(body), secret) {
		t.Errorf("response echoes the plaintext password: %s", body)
	}
	for _, prefix := range []string{"$2a$", "$2b$", "$2y$"} {
		if strings.Contains(string(body), prefix) {
			t.Errorf("response contains a bcrypt hash: %s", body)
		}
	}
}

func assertNoSQLInternals(t *testing.T, body []byte) {
	t.Helper()
	lower := strings.ToLower(string(body))
	for _, leak := range []string{
		"syntax error", "sqlstate", "pgx", "pq:", "select ", "insert ", "update ", "delete ",
	} {
		if strings.Contains(lower, leak) {
			t.Errorf("response leaks SQL internals (%q): %s", leak, body)
		}
	}
}
