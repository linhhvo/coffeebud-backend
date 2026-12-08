package tests

// SEC-02: session cookie flags, 7-day validity, logout and restart
// invalidation, and replay after logout. README.md "Authentication": the JWT
// cookie is HttpOnly, Secure, SameSite=None, valid for 7 days; sessions live in
// server memory so a restart invalidates them; logout ends the session.

import (
	"net/http"
	"testing"
	"time"
)

func TestSEC02_SessionLifecycle(t *testing.T) {
	app := newTestApp(t)
	username := uniqueID("sec-session")
	password := "pw-" + username
	app.mustStatus(201, "POST", "/api/auth/register", jsonBody(map[string]string{
		"username": username,
		"password": password,
	}), nil)

	resp, raw, err := app.request("POST", "/api/auth/login", jsonBody(map[string]string{
		"username": username,
		"password": password,
	}), nil)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("login = %d, want 200: %s", resp.StatusCode, raw)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == cookieName() {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatalf("login did not set the %q cookie: %s", cookieName(), raw)
	}

	if !cookie.HttpOnly {
		t.Errorf("session cookie is not HttpOnly: %+v", cookie)
	}
	if !cookie.Secure {
		t.Errorf("session cookie is not Secure: %+v", cookie)
	}
	if cookie.SameSite != http.SameSiteNoneMode {
		t.Errorf("session cookie SameSite = %v, want None", cookie.SameSite)
	}
	lifetime := sessionLifetime(cookie)
	if lifetime == 0 {
		t.Errorf("cannot observe the documented 7-day session lifetime on the cookie or its JWT claims")
	} else if lifetime < 6*24*time.Hour || lifetime > 8*24*time.Hour {
		t.Errorf("session lifetime = %s, want about 7 days", lifetime)
	}

	app.mustStatus(200, "GET", "/api/auth/validate", nil, cookie)

	// Logout must invalidate the session; replaying the old cookie is rejected.
	app.mustStatus(200, "POST", "/api/auth/logout", nil, cookie)
	if code, body := app.do("GET", "/api/auth/validate", nil, cookie); code != http.StatusUnauthorized {
		t.Errorf("validate after logout = %d, want 401: %s", code, body)
	}
	if code, body := app.do("GET", "/api/devices", nil, cookie); code != http.StatusUnauthorized {
		t.Errorf("devices with a logged-out cookie = %d, want 401: %s", code, body)
	}

	// A fresh login works, then a new app instance (a restart: fresh in-memory
	// session store, same database) must reject that cookie.
	cookie2, status, raw := app.loginAs(username, password)
	if status != 200 || cookie2 == nil {
		t.Fatalf("second login = %d, want 200 with a cookie: %s", status, raw)
	}
	app.mustStatus(200, "GET", "/api/auth/validate", nil, cookie2)

	restarted := newTestApp(t)
	if code, body := restarted.do("GET", "/api/auth/validate", nil, cookie2); code != http.StatusUnauthorized {
		t.Errorf("validate after restart = %d, want 401: %s", code, body)
	}
	// The cookie itself is still valid on the original instance, so the 401
	// above is the restart, not a malformed cookie.
	app.mustStatus(200, "GET", "/api/auth/validate", nil, cookie2)
}
