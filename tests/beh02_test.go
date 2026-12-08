package tests

// BEH-02: stats/mood core. README.md "How a day is calculated": coffee is met
// at <= coffee_limit (zero coffees count as met), break/water at <= their
// average interval, no break/water activity is not met, happy = all three,
// sad = none, neutral otherwise. The oracle in
// test-plan.md uses Europe/Helsinki, wake 09:00, sleep 22:00 (D = 780) and two
// water events at 10:00 and 14:00: intervals 60/240/480, average 260 > 45, so
// mood is sad.

import (
	"testing"
)

func TestBEH02_StatsAndMood(t *testing.T) {
	t.Run("oracle: water over the limit and no break is neutral", func(t *testing.T) {
		app := newTestApp(t)
		_, _, cookie := app.newUserWithID()
		dev := app.newDeviceID()
		app.pairConfirmedDevice(cookie, dev)
		app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
			"water_interval": 45,
			"coffee_limit":   6,
			"break_interval": 120,
			"wakeup_time":    "0000-01-01T09:00:00Z",
			"sleep_time":     "0000-01-01T22:00:00Z",
			"timezone":       "Europe/Helsinki",
		}), cookie)

		body := `[{"type":"water","timestamp":"2020-01-05T10:00:00+02:00"},` +
			`{"type":"water","timestamp":"2020-01-05T14:00:00+02:00"}]`
		app.mustStatus(200, "PUT", "/api/sync/"+dev, []byte(body), nil)

		d := app.daily(cookie, "2020-01-05")
		if d.AvgWaterInterval == nil || *d.AvgWaterInterval != 260 {
			t.Errorf("avg_water_interval = %v, want 260", d.AvgWaterInterval)
		}
		if d.AvgBreakInterval != nil {
			t.Errorf("avg_break_interval = %v, want null (no break activity)", d.AvgBreakInterval)
		}
		if d.TotalCoffee != 0 {
			t.Errorf("total_coffee = %d, want 0", d.TotalCoffee)
		}
		if d.AvgMood != "neutral" {
			t.Errorf("avg_mood = %q, want neutral (coffee met, water and break not met)", d.AvgMood)
		}
	})

	t.Run("all habits met is happy", func(t *testing.T) {
		app := newTestApp(t)
		_, _, cookie := app.newUserWithID()
		dev := app.newDeviceID()
		app.pairConfirmedDevice(cookie, dev)
		app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
			"water_interval": 1440,
			"coffee_limit":   10,
			"break_interval": 1440,
			"wakeup_time":    "0000-01-01T00:00:00Z",
			"sleep_time":     "0000-01-01T23:59:00Z",
			"timezone":       "Europe/Helsinki",
		}), cookie)

		body := `[{"type":"coffee","timestamp":"2020-01-06T10:00:00+02:00"},` +
			`{"type":"water","timestamp":"2020-01-06T11:00:00+02:00"},` +
			`{"type":"break","timestamp":"2020-01-06T12:00:00+02:00"}]`
		app.mustStatus(200, "PUT", "/api/sync/"+dev, []byte(body), nil)

		d := app.daily(cookie, "2020-01-06")
		if d.TotalCoffee != 1 {
			t.Errorf("total_coffee = %d, want 1", d.TotalCoffee)
		}
		if d.AvgWaterInterval == nil || d.AvgBreakInterval == nil {
			t.Errorf("averages = %v/%v, want both set", d.AvgWaterInterval, d.AvgBreakInterval)
		}
		if d.AvgMood != "happy" {
			t.Errorf("avg_mood = %q, want happy", d.AvgMood)
		}
	})

	t.Run("one habit met is neutral; empty future day is empty", func(t *testing.T) {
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
			"timezone":       "Europe/Helsinki",
		}), cookie)

		app.mustStatus(200, "PUT", "/api/sync/"+dev,
			[]byte(`[{"type":"coffee","timestamp":"2020-01-07T10:00:00+02:00"}]`), nil)

		d := app.daily(cookie, "2020-01-07")
		if d.TotalCoffee != 1 {
			t.Errorf("total_coffee = %d, want 1", d.TotalCoffee)
		}
		if d.AvgWaterInterval != nil || d.AvgBreakInterval != nil {
			t.Errorf("averages = %v/%v, want both null (no activity)", d.AvgWaterInterval, d.AvgBreakInterval)
		}
		if d.AvgMood != "neutral" {
			t.Errorf("avg_mood = %q, want neutral", d.AvgMood)
		}

		future := app.daily(cookie, "2999-01-01")
		if future.TotalCoffee != 0 || future.AvgWaterInterval != nil || future.AvgBreakInterval != nil || future.AvgMood != "" {
			t.Errorf("future day = %+v, want empty", future)
		}
	})
}
