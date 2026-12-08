package tests

// CRASH-01: table-driven bad input across the API. README.md "Common status
// codes": 400 means the body, path or query parameters are not in the expected
// format. README.md "PUT /api/sync/:deviceId": the body must be a JSON array of
// events with a known type and an RFC3339 timestamp. Plan CRASH-01: no panic,
// hang, path traversal, or write on rejection.

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

type badBody struct {
	name string
	body []byte
}

func deeplyNested(depth int) []byte {
	return []byte(strings.Repeat("[", depth) + strings.Repeat("]", depth))
}

func TestCRASH01_BadInput(t *testing.T) {
	app := newTestApp(t)
	_, cookie := app.newUser()
	dev := app.newDeviceID()
	app.pairConfirmedDevice(cookie, dev)

	beforeActs := len(app.activities(cookie))
	beforeCfg := app.config(cookie)
	beforePet := app.pet(cookie)
	beforeBattery := batteryOf(app.devices(cookie), dev)

	// Bodies that are invalid for every JSON endpoint: empty, truncated, null
	// or wrong top-level shape, wrong field type, deeply nested, oversized.
	generic := []badBody{
		{"empty", nil},
		{"truncated-json", []byte(`{"username":`)},
		{"null", []byte(`null`)},
		{"json-array", []byte(`[]`)},
		{"json-string", []byte(`"x"`)},
		{"deeply-nested", deeplyNested(100_000)},
		{"oversized", bytes.Repeat([]byte("x"), 2<<20)},
	}

	endpoints := []struct {
		name    string
		method  string
		path    string
		cookie  *http.Cookie
		wrongTy []byte
	}{
		{"register", "POST", "/api/auth/register", nil, []byte(`{"username":123,"password":"p"}`)},
		{"login", "POST", "/api/auth/login", nil, []byte(`{"username":123,"password":"p"}`)},
		{"configs", "POST", "/api/configs", cookie, []byte(`{"water_interval":"x"}`)},
		{"pet-avatars", "POST", "/api/pet/avatars", cookie, []byte(`{"happy_avatar_url":123}`)},
	}

	for _, ep := range endpoints {
		bodies := generic
		if ep.name == "configs" || ep.name == "pet-avatars" {
			// `null` binds to zero values and is not clearly a format error for
			// endpoints whose fields are all optional; the plan's null case is
			// covered on the strict endpoints below.
			bodies = append([]badBody{}, generic...)
			for i := range bodies {
				if bodies[i].name == "null" {
					bodies = append(bodies[:i], bodies[i+1:]...)
					break
				}
			}
		}
		bodies = append(bodies, badBody{"wrong-type", ep.wrongTy})
		for _, b := range bodies {
			t.Run(ep.name+"/"+b.name, func(t *testing.T) {
				code, raw := app.do(ep.method, ep.path, b.body, ep.cookie)
				if code != http.StatusBadRequest {
					t.Errorf("%s %s with %s body = %d, want 400: %s", ep.method, ep.path, b.name, code, raw)
				}
			})
		}
	}

	// Event-specific invalid entries for the sync body.
	badEvents := []badBody{
		{"not-an-array", []byte(`{"type":"water"}`)},
		{"unknown-type", []byte(`[{"type":"tea","timestamp":"2026-01-01T09:00:00Z"}]`)},
		{"missing-type", []byte(`[{"timestamp":"2026-01-01T09:00:00Z"}]`)},
		{"missing-timestamp", []byte(`[{"type":"water"}]`)},
		{"bad-timestamp", []byte(`[{"type":"water","timestamp":"yesterday"}]`)},
		{"wrong-type-field", []byte(`[{"type":123,"timestamp":"2026-01-01T09:00:00Z"}]`)},
		{"non-object-entry", []byte(`["water"]`)},
		{"deeply-nested", deeplyNested(100_000)},
		{"oversized", bytes.Repeat([]byte("x"), 2<<20)},
	}
	for _, b := range badEvents {
		t.Run("sync-put/"+b.name, func(t *testing.T) {
			code, raw := app.do("PUT", "/api/sync/"+dev, b.body, nil)
			if code != http.StatusBadRequest {
				t.Errorf("PUT /api/sync with %s body = %d, want 400: %s", b.name, code, raw)
			}
		})
	}

	// Rejected requests must not have written activity, device, config or pet.
	if got := len(app.activities(cookie)); got != beforeActs {
		t.Errorf("activities after rejected bodies = %d, want %d", got, beforeActs)
	}
	if got := batteryOf(app.devices(cookie), dev); got != beforeBattery {
		t.Errorf("battery after rejected bodies = %d, want %d", got, beforeBattery)
	}
	if got := app.config(cookie); got != beforeCfg {
		t.Errorf("config after rejected bodies = %+v, want %+v", got, beforeCfg)
	}
	if got := app.pet(cookie); got != beforePet {
		t.Errorf("pet avatars after rejected bodies = %+v, want %+v", got, beforePet)
	}

	// A null body means "no new events": the device is still updated.
	app.mustStatus(200, "PUT", "/api/sync/"+dev, []byte(`null`), nil)

	unknown := app.newDeviceID()
	longID := strings.Repeat("a", 4096)
	traversal := "%2e%2e%2f%2e%2e%2fetc%2fpasswd"

	cases := []struct {
		name   string
		method string
		path   string
		body   []byte
		cookie *http.Cookie
		want   []int
	}{
		{"battery-not-int-post", "POST", "/api/sync/" + dev + "?battery=abc", nil, nil, []int{400}},
		{"battery-not-int-put", "PUT", "/api/sync/" + dev + "?battery=abc", []byte(`[]`), nil, []int{400}},
		{"avatar-invalid-mood", "GET", "/api/sync/" + dev + "/avatars/smile", nil, nil, []int{400}},
		{"avatar-oversized-mood", "GET", "/api/sync/" + dev + "/avatars/" + strings.Repeat("a", 5000), nil, nil, []int{400}},
		{"avatar-unknown-device", "GET", "/api/sync/" + unknown + "/avatars/happy", nil, nil, []int{404}},
		{"configs-unknown-device", "GET", "/api/sync/" + unknown + "/configs", nil, nil, []int{404}},
		{"configs-long-id", "GET", "/api/sync/" + longID + "/configs", nil, nil, []int{400, 404}},
		{"configs-space-id", "GET", "/api/sync/%20/configs", nil, nil, []int{400, 404}},
		{"configs-traversal", "GET", "/api/sync/" + traversal + "/configs", nil, nil, []int{400, 404}},
		{"delete-long-id", "DELETE", "/api/devices/" + longID, nil, cookie, []int{400, 404}},
		{"delete-traversal", "DELETE", "/api/devices/" + traversal, nil, cookie, []int{400, 404}},
		{"daily-missing-date", "GET", "/api/stat/daily", nil, cookie, []int{400}},
		{"weekly-missing-date", "GET", "/api/stat/weekly", nil, cookie, []int{400}},
		{"monthly-missing-date", "GET", "/api/stat/monthly", nil, cookie, []int{400}},
		{"daily-bad-date", "GET", "/api/stat/daily?date=not-a-date", nil, cookie, []int{400}},
		{"weekly-bad-date", "GET", "/api/stat/weekly?date=12-05-2026", nil, cookie, []int{400}},
		{"monthly-bad-date", "GET", "/api/stat/monthly?date=05/12/2026", nil, cookie, []int{400}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, raw := app.do(tc.method, tc.path, tc.body, tc.cookie)
			ok := false
			for _, want := range tc.want {
				if code == want {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%s %s = %d, want one of %v: %s", tc.method, tc.path, code, tc.want, raw)
			}
		})
	}

	// README.md "PUT /api/sync/:deviceId": an omitted or empty battery keeps the
	// last reported level.
	app.mustStatus(200, "PUT", "/api/sync/"+dev+"?battery=42", []byte(`[]`), nil)
	app.mustStatus(200, "PUT", "/api/sync/"+dev, []byte(`[]`), nil)
	if got := batteryOf(app.devices(cookie), dev); got != 42 {
		t.Errorf("battery after omitting it = %d, want 42", got)
	}
	app.mustStatus(200, "PUT", "/api/sync/"+dev+"?battery=42", []byte(`[]`), nil)
	app.mustStatus(200, "PUT", "/api/sync/"+dev+"?battery=", []byte(`[]`), nil)
	if got := batteryOf(app.devices(cookie), dev); got != 42 {
		t.Errorf("battery after an empty value = %d, want 42", got)
	}

	// A traversal-looking path must not crash the server, whatever the router
	// does with it.
	if code, raw := app.do("POST", "/api/devices/pair/"+traversal, nil, cookie); code >= 500 {
		t.Errorf("pair with traversal id = %d: %s", code, raw)
	}
	if code, raw := app.do("POST", "/api/sync/"+traversal, nil, nil); code >= 500 {
		t.Errorf("sync announce with traversal id = %d: %s", code, raw)
	}

	if code, raw := app.do("GET", "/api/devices", nil, cookie); code != 200 {
		t.Fatalf("server not serving after bad input: %d %s", code, raw)
	}
}
