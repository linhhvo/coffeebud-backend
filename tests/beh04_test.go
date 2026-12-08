package tests

// BEH-04: config validation and partial update. README.md "POST /api/configs":
// 400 for a wrong type or format, 200 on success, "Fields left out keep their
// current value". The updated rules must affect subsequent stats/mood.

import (
	"net/http"
	"testing"
	"time"
)

func TestBEH04_ConfigValidationAndPartialUpdate(t *testing.T) {
	app := newTestApp(t)
	_, _, cookie := app.newUserWithID()
	dev := app.newDeviceID()
	app.pairConfirmedDevice(cookie, dev)

	invalid := []struct {
		name string
		body []byte
	}{
		{"wrong-type", jsonBody(map[string]any{"water_interval": "x"})},
		{"bad-wakeup", jsonBody(map[string]any{"wakeup_time": "not-a-timestamp"})},
		{"bad-timezone", jsonBody(map[string]any{"timezone": "Not/AZone"})},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if code, raw := app.do("POST", "/api/configs", tc.body, cookie); code != http.StatusBadRequest {
				t.Errorf("config with %s = %d, want 400: %s", tc.name, code, raw)
			}
		})
	}

	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 1,
		"coffee_limit":   10,
		"break_interval": 1,
		"wakeup_time":    "0000-01-01T00:00:00Z",
		"sleep_time":     "0000-01-01T23:59:00Z",
		"timezone":       "UTC",
	}), cookie)
	// Partial update: only water_interval is sent.
	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 1440,
	}), cookie)

	cfg := app.config(cookie)
	if cfg.WaterInterval != 1440 {
		t.Errorf("water_interval = %d, want 1440", cfg.WaterInterval)
	}
	if cfg.CoffeeLimit != 10 || cfg.BreakInterval != 1 || cfg.Timezone != "UTC" {
		t.Errorf("partial update changed other fields: %+v", cfg)
	}
	wake, err := time.Parse(time.RFC3339, cfg.WakeupTime)
	if err != nil || wake.Hour() != 0 || wake.Minute() != 0 {
		t.Errorf("wakeup_time = %q, want 00:00", cfg.WakeupTime)
	}
	sleep, err := time.Parse(time.RFC3339, cfg.SleepTime)
	if err != nil || sleep.Hour() != 23 || sleep.Minute() != 59 {
		t.Errorf("sleep_time = %q, want 23:59", cfg.SleepTime)
	}

	// The updated rules change the mood for the same recorded events:
	// water 1440 met, coffee 10 met, break 1 not met -> neutral;
	// then break 1440 -> all met -> happy.
	body := `[{"type":"coffee","timestamp":"2020-01-08T10:00:00Z"},` +
		`{"type":"water","timestamp":"2020-01-08T11:00:00Z"},` +
		`{"type":"break","timestamp":"2020-01-08T12:00:00Z"}]`
	app.mustStatus(200, "PUT", "/api/sync/"+dev, []byte(body), nil)
	if d := app.daily(cookie, "2020-01-08"); d.AvgMood != "neutral" {
		t.Errorf("avg_mood with break_interval 1 = %q, want neutral", d.AvgMood)
	}
	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"break_interval": 1440,
	}), cookie)
	if d := app.daily(cookie, "2020-01-08"); d.AvgMood != "happy" {
		t.Errorf("avg_mood with break_interval 1440 = %q, want happy", d.AvgMood)
	}
}
