package tests

// SEC-06: password handling. README.md "Auth": passwords are hashed with
// bcrypt, up to 72 bytes; the register example returns "password": "".
// Plan SEC-06: no plaintext/hash in responses, bcrypt's 72-byte truncation must
// not let a different password authenticate, and duplicate registration must
// not take over an account.

import (
	"net/http"
	"strings"
	"testing"
)

func TestSEC06_PasswordHandling(t *testing.T) {
	app := newTestApp(t)

	t.Run("responses never echo the password or a hash", func(t *testing.T) {
		username := uniqueID("sec-pw")
		password := "s3cret-" + username
		code, raw := app.do("POST", "/api/auth/register", jsonBody(map[string]string{
			"username": username,
			"password": password,
		}), nil)
		if code != http.StatusCreated {
			t.Fatalf("register = %d, want 201: %s", code, raw)
		}
		assertNoSecret(t, raw, password)

		cookie, status, raw := app.loginAs(username, password)
		if status != http.StatusOK || cookie == nil {
			t.Fatalf("login = %d, want 200: %s", status, raw)
		}
		assertNoSecret(t, raw, password)

		_, status, raw = app.loginAs(username, password+"-wrong")
		if status != http.StatusUnauthorized {
			t.Errorf("wrong-password login = %d, want 401: %s", status, raw)
		}
		assertNoSecret(t, raw, password)

		// An unknown user must look exactly like a wrong password.
		if _, status, raw := app.loginAs(uniqueID("sec-no-user"), password); status != http.StatusUnauthorized {
			t.Errorf("unknown-user login = %d, want 401: %s", status, raw)
		}
	})

	t.Run("login is rate limited", func(t *testing.T) {
		app := newTestApp(t)
		limited := false
		for i := 0; i < 100 && !limited; i++ {
			code, _ := app.do("POST", "/api/auth/login", jsonBody(map[string]string{
				"username": "nobody",
				"password": "password123",
			}), nil)
			limited = code == http.StatusTooManyRequests
		}
		if !limited {
			t.Error("100 rapid logins were never rate limited")
		}
	})

	t.Run("duplicate registration cannot take over an account", func(t *testing.T) {
		username := uniqueID("sec-dup")
		first := "first-password"
		second := "second-password"
		app.mustStatus(201, "POST", "/api/auth/register", jsonBody(map[string]string{
			"username": username,
			"password": first,
		}), nil)

		code, raw := app.do("POST", "/api/auth/register", jsonBody(map[string]string{
			"username": username,
			"password": second,
		}), nil)
		if code != http.StatusConflict {
			t.Errorf("duplicate registration = %d, want 409: %s", code, raw)
		}
		if cookie, status, raw := app.loginAs(username, first); status != http.StatusOK || cookie == nil {
			t.Errorf("original password stopped working: %d %s", status, raw)
		}
		if _, status, raw := app.loginAs(username, second); status == http.StatusOK {
			t.Errorf("second registration's password authenticated: %s", raw)
		}
	})

	t.Run("bcrypt 72-byte truncation cannot authenticate another password", func(t *testing.T) {
		username := uniqueID("sec-72")
		long := strings.Repeat("a", 72) + "DIFFERENT"
		code, raw := app.do("POST", "/api/auth/register", jsonBody(map[string]string{
			"username": username,
			"password": long,
		}), nil)
		if code == http.StatusBadRequest {
			return // rejecting passwords over 72 bytes is safe
		}
		if code != http.StatusCreated {
			t.Fatalf("register with a >72-byte password = %d: %s", code, raw)
		}
		assertNoSecret(t, raw, long)

		if _, status, raw := app.loginAs(username, long); status != http.StatusOK {
			t.Errorf("exact long password login = %d, want 200: %s", status, raw)
		}
		if _, status, raw := app.loginAs(username, strings.Repeat("a", 72)); status == http.StatusOK {
			t.Errorf("the 72-byte prefix authenticated a >72-byte password: %s", raw)
		}
	})
}
