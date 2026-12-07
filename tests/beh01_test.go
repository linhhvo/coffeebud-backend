package tests

// BEH-01: broadcast ordering/consistency. README.md "/ws": DEVICE_UPDATED is
// sent after the device is updated and its events are stored; DATA_UPDATED
// after mood recalculation. A failed sync must not emit success events.

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestBEH01_BroadcastOrdering(t *testing.T) {
	app := newTestApp(t)
	_, _, cookie := app.newUserWithID()
	dev := app.newDeviceID()
	app.pairConfirmedDevice(cookie, dev)
	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 45,
		"coffee_limit":   10,
		"break_interval": 120,
		"wakeup_time":    "0000-01-01T00:00:00Z",
		"sleep_time":     "0000-01-01T23:59:00Z",
		"timezone":       "UTC",
	}), cookie)

	ws, status := app.dialWS(cookie)
	if status != 101 {
		t.Fatalf("websocket handshake = %d, want 101", status)
	}
	defer ws.close()

	eventTime := time.Now().UTC().Truncate(time.Minute)
	body := fmt.Sprintf(`[{"type":"water","timestamp":%q}]`, eventTime.Format(time.RFC3339))
	app.mustStatus(200, "PUT", "/api/sync/"+dev, []byte(body), nil)

	first := ws.readText(t, 10*time.Second)
	if !strings.Contains(string(first), "DEVICE_UPDATED") {
		t.Fatalf("first event = %s, want DEVICE_UPDATED", first)
	}

	// On DEVICE_UPDATED the event is already persisted and visible to stats.
	acts := decodeData[[]activity](t, app.mustStatus(200, "GET", "/api/activities", nil, cookie))
	found := false
	for _, a := range acts {
		if ts, err := time.Parse(time.RFC3339, a.Timestamp); err == nil && ts.Equal(eventTime) {
			found = true
		}
	}
	if !found {
		t.Errorf("activity not persisted before DEVICE_UPDATED")
	}
	today := time.Now().UTC().Format("2006-01-02")
	if d := app.daily(cookie, today); d.AvgWaterInterval == nil {
		t.Errorf("stats do not see the new water event on DEVICE_UPDATED")
	}

	second := ws.readText(t, 10*time.Second)
	if !strings.Contains(string(second), "DATA_UPDATED") {
		t.Errorf("second event = %s, want DATA_UPDATED", second)
	}

	// A rejected sync stores nothing and emits no success events.
	before := len(app.activities(cookie))
	if code, raw := app.do("PUT", "/api/sync/"+dev, []byte(`[{"type":"tea","timestamp":"2020-01-01T10:00:00Z"}]`), nil); code != 400 {
		t.Fatalf("invalid sync = %d, want 400: %s", code, raw)
	}
	ws.expectNoText(t, 2*time.Second)
	if got := len(app.activities(cookie)); got != before {
		t.Errorf("activities after failed sync = %d, want %d", got, before)
	}
}
