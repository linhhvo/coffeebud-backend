package tests

// SEC-04: CSRF/origin checks. README.md "Authentication": the cookie is
// SameSite=None and "The server only accepts cross-origin requests from the
// origin set in ALLOWED_ORIGIN". Plan SEC-04: a state-changing request from a
// disallowed origin must not be honored, /ws must reject a foreign Origin
// without upgrading, and CORS must only allow ALLOWED_ORIGIN.

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestSEC04_CSRFOrigin(t *testing.T) {
	allowed := os.Getenv("ALLOWED_ORIGIN")
	if allowed == "" {
		t.Skip("ALLOWED_ORIGIN must be set for the app under test to run SEC-04")
	}
	const evil = "https://evil.example"

	app := newTestApp(t)
	_, _, cookie := app.newUserWithID()
	dev := app.newDeviceID()
	app.pairConfirmedDevice(cookie, dev)

	before := app.config(cookie)

	// State-changing requests with a valid SameSite=None cookie but a foreign
	// Origin must not be honored.
	code, raw, _ := app.doWith("POST", "/api/configs", jsonBody(map[string]int{
		"water_interval": 88,
	}), cookie, map[string]string{"Origin": evil})
	if code >= 500 {
		t.Fatalf("cross-origin config update = %d: %s", code, raw)
	}
	if got := app.config(cookie); got.WaterInterval != before.WaterInterval {
		t.Errorf("cross-origin config write was honored (status %d): %+v", code, got)
	}

	code, raw, _ = app.doWith("POST", "/api/pet/avatars", jsonBody(map[string]string{
		"happy_avatar_url":   "https://example.com/csrf-secret-happy.bmp",
		"neutral_avatar_url": "https://example.com/csrf-secret-neutral.bmp",
		"sad_avatar_url":     "https://example.com/csrf-secret-sad.bmp",
	}), cookie, map[string]string{"Origin": evil})
	if code >= 500 {
		t.Fatalf("cross-origin avatar update = %d: %s", code, raw)
	}
	pet := app.pet(cookie)
	for _, url := range []string{pet.Happy, pet.Neutral, pet.Sad} {
		if strings.Contains(url, "csrf-secret") {
			t.Errorf("cross-origin avatar write was honored (status %d): %s", code, url)
		}
	}

	unclaimed := app.newDeviceID()
	app.mustStatus(202, "POST", "/api/sync/"+unclaimed, nil, nil)
	code, raw, _ = app.doWith("POST", "/api/devices/pair/"+unclaimed, nil, cookie, map[string]string{"Origin": evil})
	if code >= 500 {
		t.Fatalf("cross-origin pair = %d: %s", code, raw)
	}
	for _, d := range app.devices(cookie) {
		if d.DeviceID == unclaimed {
			t.Errorf("cross-origin pair was honored (status %d)", code)
		}
	}

	// The allowed origin still works, so the rejections above are origin-based.
	code, raw, _ = app.doWith("POST", "/api/configs", jsonBody(map[string]int{
		"water_interval": 89,
	}), cookie, map[string]string{"Origin": allowed})
	if code != http.StatusOK {
		t.Fatalf("allowed-origin config update = %d, want 200: %s", code, raw)
	}
	if got := app.config(cookie); got.WaterInterval != 89 {
		t.Errorf("allowed-origin update not applied: %+v", got)
	}

	// CORS response headers only name the allowed origin.
	_, _, hdr := app.doWith("OPTIONS", "/api/configs", nil, cookie, map[string]string{
		"Origin":                        evil,
		"Access-Control-Request-Method": "POST",
	})
	if got := hdr.Get("Access-Control-Allow-Origin"); got == evil {
		t.Errorf("CORS allows the disallowed origin %q", got)
	}
	_, _, hdr = app.doWith("OPTIONS", "/api/configs", nil, cookie, map[string]string{
		"Origin":                        allowed,
		"Access-Control-Request-Method": "POST",
	})
	if got := hdr.Get("Access-Control-Allow-Origin"); got != allowed {
		t.Errorf("CORS Access-Control-Allow-Origin = %q, want %q", got, allowed)
	}

	// A foreign Origin must not upgrade the websocket even with a valid cookie.
	ws, status := app.dialWSWithOrigin(cookie, evil)
	if ws != nil {
		ws.close()
	}
	if status == http.StatusSwitchingProtocols {
		t.Fatalf("/ws upgraded with a foreign Origin")
	}
	if status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Errorf("/ws with foreign Origin = %d, want 401 or 403", status)
	}

	// The allowed origin still upgrades.
	ws, status = app.dialWSWithOrigin(cookie, allowed)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("/ws with the allowed Origin = %d, want 101", status)
	}
	ws.close()
}
