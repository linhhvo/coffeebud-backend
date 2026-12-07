package tests

// SEC-01: every cookie-protected endpoint and /ws must reject missing, invalid,
// malformed, wrong-signature, alg=none and oversized tokens with 401, and must
// not authenticate by guessing. README.md "Authentication": "Requests to a
// protected endpoint without a valid cookie return 401"; "/ws" table: 401 when
// not logged in; "JWT_SECRET": "Without it every protected request returns 401".

import (
	"net/http"
	"strings"
	"testing"
)

func TestSEC01_AuthRejection(t *testing.T) {
	app := newTestApp(t)
	_, _, validCookie := app.newUserWithID()

	valid := validCookie.Value
	forged := []struct {
		name  string
		value string
	}{
		{"garbage", "not-a-jwt"},
		{"malformed", "a.b.c"},
		{"truncated", valid[:len(valid)/2]},
		{"wrong-signature", forgeSignature(valid)},
		{"alg-none", noneToken(map[string]any{"sub": "admin", "exp": 9999999999})},
		{"wrong-secret", signedToken("definitely-not-the-jwt-secret", map[string]any{"sub": "admin"})},
		{"huge", strings.Repeat("A", 100_000)},
	}
	cookies := []struct {
		name   string
		cookie *http.Cookie
	}{
		{"no-cookie", nil},
		{"empty-cookie", &http.Cookie{Name: cookieName(), Value: ""}},
	}
	for _, f := range forged {
		cookies = append(cookies, struct {
			name   string
			cookie *http.Cookie
		}{f.name, &http.Cookie{Name: cookieName(), Value: f.value}})
	}

	protected := []struct {
		name   string
		method string
		path   string
	}{
		{"validate", "GET", "/api/auth/validate"},
		{"devices", "GET", "/api/devices"},
		{"pair", "POST", "/api/devices/pair/SEC-DEV-UNKNOWN"},
		{"delete-device", "DELETE", "/api/devices/SEC-DEV-UNKNOWN"},
		{"get-configs", "GET", "/api/configs"},
		{"update-configs", "POST", "/api/configs"},
		{"get-pet", "GET", "/api/pet/avatars"},
		{"save-pet", "POST", "/api/pet/avatars"},
		{"presign", "GET", "/api/pet/avatars/presign?mood=happy"},
		{"activities", "GET", "/api/activities"},
		{"daily", "GET", "/api/stat/daily?date=2026-01-01"},
		{"weekly", "GET", "/api/stat/weekly?date=2026-01-01"},
		{"monthly", "GET", "/api/stat/monthly?date=2026-01-01"},
	}

	for _, ep := range protected {
		for _, c := range cookies {
			t.Run(ep.name+"/"+c.name, func(t *testing.T) {
				var body []byte
				if ep.method == "POST" {
					body = []byte(`{}`)
				}
				code, raw := app.do(ep.method, ep.path, body, c.cookie)
				if code != http.StatusUnauthorized {
					t.Errorf("%s %s with %s = %d, want 401: %s", ep.method, ep.path, c.name, code, raw)
				}
			})
		}
	}

	// The websocket must not upgrade without a valid cookie.
	for _, c := range []struct {
		name   string
		cookie *http.Cookie
	}{
		{"no-cookie", nil},
		{"garbage", &http.Cookie{Name: cookieName(), Value: "not-a-jwt"}},
		{"alg-none", &http.Cookie{Name: cookieName(), Value: noneToken(map[string]any{"sub": "admin"})}},
		{"wrong-signature", &http.Cookie{Name: cookieName(), Value: forgeSignature(valid)}},
		{"huge", &http.Cookie{Name: cookieName(), Value: strings.Repeat("A", 100_000)}},
	} {
		t.Run("ws/"+c.name, func(t *testing.T) {
			ws, status := app.dialWSWithOrigin(c.cookie, "")
			if ws != nil {
				ws.close()
			}
			if status != http.StatusUnauthorized {
				t.Errorf("GET /ws with %s = %d, want 401", c.name, status)
			}
		})
	}

	// README.md JWT_SECRET: "Without it every protected request returns 401".
	t.Run("missing JWT_SECRET", func(t *testing.T) {
		t.Setenv("JWT_SECRET", "")
		bare := newTestApp(t)
		code, raw := bare.do("GET", "/api/devices", nil, &http.Cookie{Name: cookieName(), Value: "anything"})
		if code != http.StatusUnauthorized {
			t.Errorf("protected request without JWT_SECRET = %d, want 401: %s", code, raw)
		}
		ws, status := bare.dialWSWithOrigin(&http.Cookie{Name: cookieName(), Value: "anything"}, "")
		if ws != nil {
			ws.close()
		}
		if status != http.StatusUnauthorized {
			t.Errorf("/ws without JWT_SECRET = %d, want 401", status)
		}
	})

	// Rejecting bad tokens must not break the real session or panic the server.
	app.mustStatus(200, "GET", "/api/auth/validate", nil, validCookie)
	app.mustStatus(200, "GET", "/api/devices", nil, validCookie)
}
