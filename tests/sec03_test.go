package tests

// SEC-03: cross-user access (IDOR). Plan SEC-03: user A must not read or
// change user B's devices, configs, pet/avatars, activities or stats, must not
// pair/delete B's device, and must not receive B's websocket events. README.md
// "Devices"/"Habit Rules"/"Pet Avatars"/"Activities"/"Statistics" are all
// scoped to the logged-in user; "pair" returns 409 when already claimed and
// "remove" returns 404 for a device the user does not own.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSEC03_CrossUserAccess(t *testing.T) {
	app := newTestApp(t)
	_, aID, aCookie := app.newUserWithID()
	_, bID, bCookie := app.newUserWithID()

	aDev := app.newDeviceID()
	app.pairConfirmedDevice(aCookie, aDev)
	bDev := app.newDeviceID()
	app.pairConfirmedDevice(bCookie, bDev)

	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 11,
	}), aCookie)
	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 77,
		"coffee_limit":   7,
		"break_interval": 177,
		"wakeup_time":    "0000-01-01T07:00:00Z",
		"sleep_time":     "0000-01-01T20:00:00Z",
		"timezone":       "Europe/Helsinki",
	}), bCookie)

	bSecret := "b-user-secret"
	app.mustStatus(200, "POST", "/api/pet/avatars", jsonBody(map[string]string{
		"happy_avatar_url":   "https://coffeebud-assets.linhvo.me/" + bSecret + "-happy.bmp",
		"neutral_avatar_url": "https://coffeebud-assets.linhvo.me/" + bSecret + "-neutral.bmp",
		"sad_avatar_url":     "https://coffeebud-assets.linhvo.me/" + bSecret + "-sad.bmp",
	}), bCookie)

	for i := 0; i < 5; i++ {
		body := fmt.Sprintf(`[{"type":"coffee","timestamp":"2026-01-02T%02d:00:00Z"}]`, 10+i)
		app.mustStatus(200, "PUT", "/api/sync/"+bDev, []byte(body), nil)
	}

	// Device lists are filtered per user.
	for _, d := range app.devices(aCookie) {
		if d.DeviceID == bDev {
			t.Errorf("A's device list contains B's device %s", bDev)
		}
	}
	bOwned := false
	for _, d := range app.devices(bCookie) {
		if d.DeviceID == bDev {
			bOwned = true
			if d.UserID != bID {
				t.Errorf("B's device user_id = %s, want %s", d.UserID, bID)
			}
		}
	}
	if !bOwned {
		t.Fatalf("setup: B's device %s missing", bDev)
	}

	// Pairing and deleting B's device must be denied and leave it untouched.
	if code, raw := app.do("POST", "/api/devices/pair/"+bDev, nil, aCookie); code != http.StatusConflict {
		t.Errorf("A pairing B's device = %d, want 409: %s", code, raw)
	}
	if code, raw := app.do("DELETE", "/api/devices/"+bDev, nil, aCookie); code != http.StatusNotFound {
		t.Errorf("A deleting B's device = %d, want 404: %s", code, raw)
	}
	bStillThere := false
	for _, d := range app.devices(bCookie) {
		if d.DeviceID == bDev {
			bStillThere = true
		}
	}
	if !bStillThere {
		t.Fatalf("B's device %s was removed by A", bDev)
	}

	// Configs are per user.
	aCfg := app.config(aCookie)
	if aCfg.UserID != aID {
		t.Errorf("A's config user_id = %s, want %s", aCfg.UserID, aID)
	}
	if aCfg.WaterInterval != 11 {
		t.Errorf("A's water_interval = %d, want A's own 11 (B's is 77)", aCfg.WaterInterval)
	}
	if bCfg := app.config(bCookie); bCfg.WaterInterval != 77 || bCfg.UserID != bID {
		t.Errorf("B's config changed or wrong owner: %+v", bCfg)
	}

	// Pet avatars are per user.
	aPet := app.pet(aCookie)
	if aPet.UserID != aID || aPet.DeviceID != aDev {
		t.Errorf("A's pet owner/device = %s/%s, want %s/%s", aPet.UserID, aPet.DeviceID, aID, aDev)
	}
	for _, url := range []string{aPet.Happy, aPet.Neutral, aPet.Sad} {
		if strings.Contains(url, bSecret) {
			t.Errorf("A's pet exposes B's avatar URL: %s", url)
		}
	}
	if bPet := app.pet(bCookie); !strings.Contains(bPet.Happy, bSecret) {
		t.Errorf("setup: B's avatar URL missing: %+v", bPet)
	}

	// Activities and stats are per user.
	const bTimestamp = "2026-01-02T10:00:00Z"
	for _, e := range app.activities(aCookie) {
		if e.Timestamp == bTimestamp {
			t.Errorf("A's activities contain B's event at %s", bTimestamp)
		}
	}
	foundBEvent := false
	for _, e := range app.activities(bCookie) {
		if e.Timestamp == bTimestamp {
			foundBEvent = true
		}
	}
	if !foundBEvent {
		t.Fatalf("setup: B's activity at %s missing", bTimestamp)
	}
	if got := app.daily(aCookie, "2026-01-02"); got.TotalCoffee != 0 {
		t.Errorf("A's daily total_coffee = %d, want 0 (B has 5)", got.TotalCoffee)
	}
	if got := app.daily(bCookie, "2026-01-02"); got.TotalCoffee != 5 {
		t.Errorf("B's daily total_coffee = %d, want 5", got.TotalCoffee)
	}

	// Websocket events are per user: A must never see B's device id.
	wsA, status := app.dialWS(aCookie)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("A websocket handshake = %d, want 101", status)
	}
	defer wsA.close()
	wsB, status := app.dialWS(bCookie)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("B websocket handshake = %d, want 101", status)
	}
	defer wsB.close()

	app.mustStatus(200, "PUT", "/api/sync/"+bDev, []byte(`[]`), nil)
	sawB := false
	for i := 0; i < 5; i++ {
		if strings.Contains(string(wsB.readText(t, 10*time.Second)), bDev) {
			sawB = true
			break
		}
	}
	if !sawB {
		t.Fatalf("B did not receive its own DEVICE_UPDATED event")
	}

	app.mustStatus(200, "PUT", "/api/sync/"+aDev, []byte(`[]`), nil)
	sawOwnEvent := false
	for i := 0; i < 10; i++ {
		payload := wsA.readText(t, 10*time.Second)
		if strings.Contains(string(payload), bDev) {
			t.Errorf("A received B's websocket event: %s", payload)
		}
		if strings.Contains(string(payload), aDev) {
			sawOwnEvent = true
			break
		}
	}
	if !sawOwnEvent {
		t.Fatalf("A did not receive its own DEVICE_UPDATED event")
	}
}
