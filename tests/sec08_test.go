package tests

// SEC-08: mass assignment. README.md "PUT /api/sync/:deviceId": "Other fields
// (device_id, user_id, interval_since_last) are ignored. The server sets the
// user from the device and calculates the interval itself." Plan SEC-08: a
// client cannot set user_id, device_id, status, paired_time or ownership fields
// through config, avatar, activity or pairing bodies.

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestSEC08_MassAssignment(t *testing.T) {
	app := newTestApp(t)
	_, aID, aCookie := app.newUserWithID()
	_, bID, bCookie := app.newUserWithID()
	aDev := app.newDeviceID()
	app.pairConfirmedDevice(aCookie, aDev)
	bDev := app.newDeviceID()
	app.pairConfirmedDevice(bCookie, bDev)

	// Register ignores a client-supplied user_id.
	username := uniqueID("sec-mass")
	code, raw := app.do("POST", "/api/auth/register", jsonBody(map[string]string{
		"username":   username,
		"password":   "pw-mass-1",
		"user_id":    bID,
		"created_at": "2000-01-01T00:00:00Z",
	}), nil)
	if code != http.StatusCreated {
		t.Fatalf("register = %d, want 201: %s", code, raw)
	}
	regID := decodeData[struct {
		UserID string `json:"user_id"`
	}](t, raw).UserID
	if regID == "" || regID == bID {
		t.Errorf("register user_id = %q, want a server-generated id, not B's %s", regID, bID)
	}

	// Config body cannot change ownership.
	code, raw = app.do("POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 33,
		"user_id":        bID,
		"device_id":      bDev,
		"status":         "confirmed",
		"paired_time":    "2000-01-01T00:00:00Z",
	}), aCookie)
	if code != http.StatusOK {
		t.Fatalf("config update = %d, want 200: %s", code, raw)
	}
	cfg := app.config(aCookie)
	if cfg.UserID != aID {
		t.Errorf("config user_id = %s, want %s", cfg.UserID, aID)
	}
	if cfg.WaterInterval != 33 {
		t.Errorf("legitimate config field not applied: %+v", cfg)
	}

	// Pet avatar body cannot change ownership or the assigned device.
	code, raw = app.do("POST", "/api/pet/avatars", jsonBody(map[string]any{
		"happy_avatar_url":   "https://coffeebud-assets.linhvo.me/a-happy.bmp",
		"neutral_avatar_url": "https://coffeebud-assets.linhvo.me/a-neutral.bmp",
		"sad_avatar_url":     "https://coffeebud-assets.linhvo.me/a-sad.bmp",
		"user_id":            bID,
		"device_id":          bDev,
		"status":             "confirmed",
	}), aCookie)
	if code != http.StatusOK {
		t.Fatalf("avatar update = %d, want 200: %s", code, raw)
	}
	pet := app.pet(aCookie)
	if pet.UserID != aID {
		t.Errorf("pet user_id = %s, want %s", pet.UserID, aID)
	}
	if pet.DeviceID != aDev {
		t.Errorf("pet device_id = %s, want A's device %s", pet.DeviceID, aDev)
	}
	if bPet := app.pet(bCookie); bPet.UserID != bID || bPet.DeviceID != bDev {
		t.Errorf("B's pet changed: %+v", bPet)
	}

	// Activity body cannot set device_id, user_id or interval_since_last.
	eventTime := "2026-01-03T10:00:00Z"
	body := fmt.Sprintf(`[{"type":"water","timestamp":%q,"device_id":%q,"user_id":%q,"interval_since_last":9999}]`, eventTime, bDev, bID)
	app.mustStatus(200, "PUT", "/api/sync/"+aDev, []byte(body), nil)

	want, err := time.Parse(time.RFC3339, eventTime)
	if err != nil {
		t.Fatalf("test timestamp: %v", err)
	}
	found := false
	for _, e := range app.activities(aCookie) {
		ts, err := time.Parse(time.RFC3339, e.Timestamp)
		if err != nil || !ts.Equal(want) {
			continue
		}
		found = true
		if e.DeviceID != aDev {
			t.Errorf("activity device_id = %s, want %s", e.DeviceID, aDev)
		}
		if e.UserID != aID {
			t.Errorf("activity user_id = %s, want %s", e.UserID, aID)
		}
		if e.IntervalSinceLast == 9999 {
			t.Errorf("client-supplied interval_since_last was stored")
		}
	}
	if !found {
		t.Fatalf("activity was not stored")
	}
	for _, e := range app.activities(bCookie) {
		if ts, err := time.Parse(time.RFC3339, e.Timestamp); err == nil && ts.Equal(want) {
			t.Errorf("A's activity leaked into B's activities")
		}
	}

	// Pairing ignores client-supplied ownership/status fields.
	massDev := app.newDeviceID()
	app.mustStatus(202, "POST", "/api/sync/"+massDev, nil, nil)
	code, raw = app.do("POST", "/api/devices/pair/"+massDev, jsonBody(map[string]string{
		"user_id":     bID,
		"status":      "confirmed",
		"paired_time": "2000-01-01T00:00:00Z",
	}), aCookie)
	if code != http.StatusOK {
		t.Fatalf("pair = %d, want 200: %s", code, raw)
	}
	foundMass := false
	for _, d := range app.devices(aCookie) {
		if d.DeviceID == massDev {
			foundMass = true
			if d.UserID != aID {
				t.Errorf("pair honored client-supplied user_id: %s", d.UserID)
			}
			if d.Status != "pending" {
				t.Errorf("pair status = %s, want pending", d.Status)
			}
		}
	}
	if !foundMass {
		t.Fatalf("pair did not add the device to A")
	}
	for _, d := range app.devices(bCookie) {
		if d.DeviceID == massDev {
			t.Errorf("mass-assigned device appears in B's list")
		}
	}
}
