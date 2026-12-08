package tests

// CRASH-04: concurrent requests for the same device/user. Plan CRASH-04: no
// duplicate events, lost updates or inconsistent state; no "concurrent map"
// panic; race detector clean. Run with go test -race.

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"
)

func concurrently(t *testing.T, n int, fn func(i int) error) {
	t.Helper()
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := fn(i); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestCRASH04_Concurrency(t *testing.T) {
	app := newTestApp(t)
	_, cookie := app.newUser()
	const n = 10

	t.Run("concurrent syncs store each event once", func(t *testing.T) {
		dev := app.newDeviceID()
		app.pairConfirmedDevice(cookie, dev)
		base := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)

		concurrently(t, n, func(i int) error {
			ts := base.Add(time.Duration(i) * time.Minute)
			body := fmt.Sprintf(`[{"type":"water","timestamp":%q}]`, ts.Format(time.RFC3339))
			code, raw, err := app.try("PUT", "/api/sync/"+dev, []byte(body), nil)
			if err != nil {
				return err
			}
			if code != 200 {
				return fmt.Errorf("sync %d = %d: %s", i, code, raw)
			}
			return nil
		})
		if t.Failed() {
			return
		}

		seen := map[int64]int{}
		for _, e := range app.activities(cookie) {
			if e.Type != "water" {
				continue
			}
			ts, err := time.Parse(time.RFC3339, e.Timestamp)
			if err != nil {
				t.Fatalf("activity timestamp %q: %v", e.Timestamp, err)
			}
			seen[ts.Unix()]++
		}
		for i := 0; i < n; i++ {
			ts := base.Add(time.Duration(i) * time.Minute)
			if got := seen[ts.Unix()]; got != 1 {
				t.Errorf("water event at %s stored %d times, want 1", ts.Format(time.RFC3339), got)
			}
		}
	})

	// README.md "POST /api/devices/pair/:deviceId": a device already claimed by
	// a user is a 409 conflict. That includes a second pair by the same user, so
	// exactly one concurrent attempt wins and the rest conflict.
	t.Run("concurrent pair attempts: one 200 and the rest 409", func(t *testing.T) {
		dev := app.newDeviceID()
		app.mustStatus(202, "POST", "/api/sync/"+dev, nil, nil)

		statuses := make(chan int, n)
		concurrently(t, n, func(i int) error {
			code, raw, err := app.try("POST", "/api/devices/pair/"+dev, nil, cookie)
			if err != nil {
				return err
			}
			statuses <- code
			if code != 200 && code != 409 {
				return fmt.Errorf("pair attempt %d = %d, want 200 or 409: %s", i, code, raw)
			}
			return nil
		})
		close(statuses)

		successes, conflicts := 0, 0
		for code := range statuses {
			switch code {
			case 200:
				successes++
			case 409:
				conflicts++
			}
		}
		if successes != 1 || conflicts != n-1 {
			t.Fatalf("concurrent pair attempts = %d successes, %d conflicts; want 1 and %d", successes, conflicts, n-1)
		}
		found := 0
		for _, d := range app.devices(cookie) {
			if d.DeviceID == dev {
				found++
			}
		}
		if found != 1 {
			t.Fatalf("%s listed %d times, want 1", dev, found)
		}

		// A sequential repeat by the same user is also a conflict, not a second link.
		if code, raw := app.do("POST", "/api/devices/pair/"+dev, nil, cookie); code != http.StatusConflict {
			t.Errorf("repeat pair by the same user = %d, want 409: %s", code, raw)
		}
	})

	t.Run("concurrent config updates keep a consistent value", func(t *testing.T) {
		before := app.config(cookie)
		values := make([]int, n)

		concurrently(t, n, func(i int) error {
			values[i] = 20 + i
			body := fmt.Sprintf(`{"water_interval":%d}`, values[i])
			code, raw, err := app.try("POST", "/api/configs", []byte(body), cookie)
			if err != nil {
				return err
			}
			if code != 200 {
				return fmt.Errorf("config update %d = %d: %s", i, code, raw)
			}
			return nil
		})
		if t.Failed() {
			return
		}

		after := app.config(cookie)
		submitted := false
		for _, v := range values {
			if after.WaterInterval == v {
				submitted = true
			}
		}
		if !submitted {
			t.Fatalf("water_interval = %d after concurrent updates, want one of %v", after.WaterInterval, values)
		}
		// Fields not in the body keep their current value (README.md
		// "POST /api/configs").
		if after.Timezone != before.Timezone || after.CoffeeLimit != before.CoffeeLimit {
			t.Errorf("concurrent updates corrupted other fields: before %+v, after %+v", before, after)
		}
	})

	if code, raw := app.do("GET", "/api/devices", nil, cookie); code != 200 {
		t.Fatalf("server not serving after concurrent requests: %d %s", code, raw)
	}
}
