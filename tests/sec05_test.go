package tests

// SEC-05: SQL injection through username, device id, date, mood, timezone and
// config values. README.md "Common status codes": bad path/query format is 400;
// plan SEC-05: parameterized queries, no data leak, authentication bypass or
// write. Login with SQL that would bypass a string-built query must fail.

import (
	"net/http"
	"net/url"
	"testing"
)

func TestSEC05_SQLInjection(t *testing.T) {
	app := newTestApp(t)
	_, aID, aCookie := app.newUserWithID()
	_, bID, bCookie := app.newUserWithID()
	bDev := app.newDeviceID()
	app.pairConfirmedDevice(bCookie, bDev)

	beforeCfg := app.config(aCookie)

	// Username: a quoted username is either rejected safely or stored and
	// matched literally. A wrong password must never authenticate.
	injUser := "x' OR '1'='1"
	injPass := "pw-injection"
	code, raw := app.do("POST", "/api/auth/register", jsonBody(map[string]string{
		"username": injUser,
		"password": injPass,
	}), nil)
	switch code {
	case 201:
		if c, status, body := app.loginAs(injUser, injPass); status != 200 || c == nil {
			t.Errorf("login with the quoted username = %d, want 200: %s", status, body)
		}
		if _, status, body := app.loginAs(injUser, "wrong"); status == http.StatusOK {
			t.Errorf("quoted username authenticated with a wrong password: %s", body)
		}
	case 400:
		// Rejecting SQL metacharacters is also safe.
	default:
		t.Errorf("register with a quoted username = %d: %s", code, raw)
	}
	if code, raw := app.do("POST", "/api/auth/login", jsonBody(map[string]string{
		"username": "' OR 1=1 --",
		"password": "anything",
	}), nil); code == http.StatusOK {
		t.Errorf("SQL injection in username authenticated: %s", raw)
	}

	// Device id: unknown ids must be treated as data, not SQL.
	injDev := url.PathEscape("x' OR '1'='1")
	if code, raw := app.do("GET", "/api/sync/"+injDev+"/configs", nil, nil); code != http.StatusNotFound {
		t.Errorf("configs for injected device id = %d, want 404: %s", code, raw)
	}
	if code, raw := app.do("DELETE", "/api/devices/"+injDev, nil, aCookie); code != http.StatusNotFound && code != http.StatusBadRequest {
		t.Errorf("delete injected device id = %d, want 400/404: %s", code, raw)
	}
	if code, raw := app.do("POST", "/api/sync/"+injDev, nil, nil); code >= 500 {
		t.Errorf("announce with injected device id = %d: %s", code, raw)
	}

	// Date and mood: documented format errors, no SQL detail in the body.
	for _, date := range []string{"2026-01-01' OR '1'='1", "2026-01-01; DROP TABLE activities; --"} {
		code, raw := app.do("GET", "/api/stat/daily?date="+url.QueryEscape(date), nil, aCookie)
		if code != http.StatusBadRequest {
			t.Errorf("stats with injected date %q = %d, want 400: %s", date, code, raw)
		}
		assertNoSQLInternals(t, raw)
	}
	code, raw = app.do("GET", "/api/sync/"+bDev+"/avatars/"+url.PathEscape("happy' OR '1'='1"), nil, nil)
	if code != http.StatusBadRequest {
		t.Errorf("avatar with injected mood = %d, want 400: %s", code, raw)
	}
	assertNoSQLInternals(t, raw)

	// Timezone and config values.
	tzUser := uniqueID("sec-tz")
	code, raw = app.do("POST", "/api/auth/register", jsonBody(map[string]string{
		"username": tzUser,
		"password": "pw-tz",
		"timezone": "UTC'; DROP TABLE users; --",
	}), nil)
	switch code {
	case 201:
		if _, status, body := app.loginAs(tzUser, "pw-tz"); status != http.StatusOK {
			t.Errorf("login after timezone injection = %d: %s", status, body)
		}
	case 400:
	default:
		t.Errorf("register with an injected timezone = %d: %s", code, raw)
	}
	if code, raw := app.do("POST", "/api/configs", jsonBody(map[string]string{
		"timezone": "UTC'; DROP TABLE users; --",
	}), aCookie); code != http.StatusBadRequest {
		t.Errorf("config with an injected timezone = %d, want 400: %s", code, raw)
	}
	if code, raw := app.do("POST", "/api/configs", jsonBody(map[string]string{
		"water_interval": "1; DROP TABLE users",
	}), aCookie); code != http.StatusBadRequest {
		t.Errorf("config with an injected integer = %d, want 400: %s", code, raw)
	}

	// Everything still works and no user's data was lost or changed.
	if got := app.config(aCookie); got != beforeCfg || got.UserID != aID {
		t.Errorf("A's config changed by injection attempts: %+v", got)
	}
	app.mustStatus(200, "GET", "/api/activities", nil, aCookie)
	app.mustStatus(200, "GET", "/api/devices", nil, bCookie)
	if cfg := app.config(bCookie); cfg.UserID != bID {
		t.Errorf("B's config owner changed: %+v", cfg)
	}
	foundB := false
	for _, d := range app.devices(bCookie) {
		if d.DeviceID == bDev {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("B's device disappeared after injection attempts")
	}
}
