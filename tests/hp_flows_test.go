package tests

// The six happy-path flows. README.md "Auth", "Pairing flow", "PUT
// /api/sync/:deviceId", "POST /api/configs", "Pet Avatars" and "Statistics".

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// HP-01: register 201, login 200 + cookie, validate 200, logout 200,
// validate after logout 401 (README.md "Auth" tables).
func hp01(t *testing.T, app *testApp, st *hpState) {
	st.user = uniqueID("hp-user")
	st.pass = "pw-" + st.user
	raw := app.mustStatus(201, "POST", "/api/auth/register", jsonBody(map[string]string{
		"username": st.user,
		"password": st.pass,
	}), nil)
	st.userID = decodeData[struct {
		UserID string `json:"user_id"`
	}](t, raw).UserID
	if st.userID == "" {
		t.Fatalf("register returned no user_id: %s", raw)
	}

	cookie, status, raw := app.loginAs(st.user, st.pass)
	if status != http.StatusOK || cookie == nil {
		t.Fatalf("login = %d, want 200 with a cookie: %s", status, raw)
	}
	st.cookie = cookie
	app.mustStatus(200, "GET", "/api/auth/validate", nil, st.cookie)
	app.mustStatus(200, "POST", "/api/auth/logout", nil, st.cookie)
	if code, raw := app.do("GET", "/api/auth/validate", nil, st.cookie); code != http.StatusUnauthorized {
		t.Errorf("validate after logout = %d, want 401: %s", code, raw)
	}
	st.cookie = nil
}

// HP-02: unknown POST 202 + NEW_DEVICE, web pair 200 pending, next device POST
// 201 confirmed + DEVICE_PAIRED, repeat POST 409 (README.md "Pairing flow").
func hp02(t *testing.T, app *testApp, st *hpState) {
	cookie, status, raw := app.loginAs(st.user, st.pass)
	if status != http.StatusOK || cookie == nil {
		t.Fatalf("login = %d, want 200: %s", status, raw)
	}
	st.cookie = cookie

	ws, status := app.dialWS(st.cookie)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("websocket handshake = %d, want 101", status)
	}
	defer ws.close()

	code, raw := app.do("POST", "/api/sync/"+st.device, nil, nil)
	if code != http.StatusAccepted {
		t.Fatalf("unknown device POST = %d, want 202: %s", code, raw)
	}
	event := ws.readText(t, 10*time.Second)
	if !strings.Contains(string(event), "NEW_DEVICE") || !strings.Contains(string(event), st.device) {
		t.Errorf("NEW_DEVICE event = %s", event)
	}

	raw = app.mustStatus(200, "POST", "/api/devices/pair/"+st.device, nil, st.cookie)
	if d := decodeData[device](t, raw); d.Status != "pending" {
		t.Errorf("pair status = %q, want pending", d.Status)
	}

	raw = app.mustStatus(201, "POST", "/api/sync/"+st.device+"?battery=80", nil, nil)
	d := decodeData[device](t, raw)
	if d.Status != "confirmed" {
		t.Errorf("confirm status = %q, want confirmed", d.Status)
	}
	if d.BatteryLevel != 80 {
		t.Errorf("confirm battery_level = %d, want 80", d.BatteryLevel)
	}
	event = ws.readText(t, 10*time.Second)
	if !strings.Contains(string(event), "DEVICE_PAIRED") {
		t.Errorf("DEVICE_PAIRED event = %s", event)
	}

	if code, raw := app.do("POST", "/api/sync/"+st.device, nil, nil); code != http.StatusConflict {
		t.Errorf("repeat confirm POST = %d, want 409: %s", code, raw)
	}
}

// HP-03: PUT two water events earlier today -> 200 non-empty mood, activities
// return both with an interval, and pet_mood_history gains one row.
func hp03(t *testing.T, app *testApp, st *hpState) {
	// README.md "How a day is calculated": a day runs from wakeup_time. Start
	// it at 00:00 so "earlier today" is inside the day whatever the clock says.
	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 10,
		"coffee_limit":   10,
		"break_interval": 120,
		"wakeup_time":    "0000-01-01T00:00:00Z",
		"sleep_time":     "0000-01-01T23:59:00Z",
		"timezone":       "UTC",
	}), st.cookie)

	db := openTestDB(t)
	var before int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pet_mood_history`).Scan(&before); err != nil {
		t.Fatalf("count pet_mood_history before sync: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Minute)
	t1, t2 := now.Add(-2*time.Minute), now.Add(-1*time.Minute)
	body := fmt.Sprintf(`[{"type":"water","timestamp":%q},{"type":"water","timestamp":%q}]`,
		t1.Format(time.RFC3339), t2.Format(time.RFC3339))
	raw := app.mustStatus(200, "PUT", "/api/sync/"+st.device+"?battery=70", []byte(body), nil)
	if mood := decodeData[struct {
		Mood string `json:"mood"`
	}](t, raw); mood.Mood == "" {
		t.Errorf("PUT response mood is empty")
	}

	raw = app.mustStatus(200, "GET", "/api/activities", nil, st.cookie)
	acts := decodeData[[]struct {
		Type      string `json:"type"`
		Timestamp string `json:"timestamp"`
		Interval  *int   `json:"interval_since_last"`
	}](t, raw)
	found := 0
	for _, a := range acts {
		if a.Type != "water" {
			continue
		}
		ts, err := time.Parse(time.RFC3339, a.Timestamp)
		if err != nil || (!ts.Equal(t1) && !ts.Equal(t2)) {
			continue
		}
		found++
		if a.Interval == nil {
			t.Errorf("interval_since_last is null for %s", a.Timestamp)
		}
	}
	if found != 2 {
		t.Errorf("activities contain %d of the two water events", found)
	}

	var after int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pet_mood_history`).Scan(&after); err != nil {
		t.Fatalf("count pet_mood_history after sync: %v", err)
	}
	if after != before+1 {
		t.Errorf("pet_mood_history rows = %d, want %d (one new row)", after, before+1)
	}
}

// HP-04: POST /api/configs 200, next PUT Rules-Need-Update 1, device GET
// returns the new value and now_timestamp, following PUT has 0.
func hp04(t *testing.T, app *testApp, st *hpState) {
	app.mustStatus(200, "POST", "/api/configs", jsonBody(map[string]any{
		"water_interval": 45,
		"coffee_limit":   6,
		"break_interval": 120,
		"wakeup_time":    "0000-01-01T00:00:00Z",
		"sleep_time":     "0000-01-01T23:59:00Z",
		"timezone":       "UTC",
	}), st.cookie)

	code, raw, hdr := app.doWith("PUT", "/api/sync/"+st.device, []byte(`[]`), nil, nil)
	if code != http.StatusOK {
		t.Fatalf("PUT after config change = %d: %s", code, raw)
	}
	if got := hdr.Get("Rules-Need-Update"); got != "1" {
		t.Errorf("Rules-Need-Update after config change = %q, want \"1\"", got)
	}

	raw = app.mustStatus(200, "GET", "/api/sync/"+st.device+"/configs", nil, nil)
	cfg := decodeData[struct {
		WaterInterval int    `json:"water_interval"`
		NowTimestamp  string `json:"now_timestamp"`
	}](t, raw)
	if cfg.WaterInterval != 45 {
		t.Errorf("device config water_interval = %d, want 45", cfg.WaterInterval)
	}
	if cfg.NowTimestamp == "" {
		t.Errorf("device config now_timestamp is empty")
	} else if _, err := time.Parse(time.RFC3339, cfg.NowTimestamp); err != nil {
		t.Errorf("now_timestamp %q is not RFC3339: %v", cfg.NowTimestamp, err)
	}

	code, raw, hdr = app.doWith("PUT", "/api/sync/"+st.device, []byte(`[]`), nil, nil)
	if code != http.StatusOK {
		t.Fatalf("second PUT = %d: %s", code, raw)
	}
	if got := hdr.Get("Rules-Need-Update"); got != "0" {
		t.Errorf("Rules-Need-Update on the following PUT = %q, want \"0\"", got)
	}
}

// HP-05: dummy R2 presign 200, saved URLs returned by GET /api/pet/avatars,
// device avatar endpoint returns non-empty binary.
func hp05(t *testing.T, app *testApp, st *hpState) {
	raw := app.mustStatus(200, "GET", "/api/pet/avatars/presign?mood=happy", nil, st.cookie)
	p := decodeData[presignResult](t, raw)
	if p.UploadURL == "" {
		t.Errorf("presign returned no upload_url")
	}
	if want := st.userID + "/happy.bmp"; p.ObjectKey != want {
		t.Errorf("presign object_key = %q, want %q", p.ObjectKey, want)
	}

	img := []byte("BM-hp-avatar")
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(img)
	}))
	defer imgSrv.Close()

	urls := map[string]string{
		"happy_avatar_url":   imgSrv.URL + "/happy.bmp",
		"neutral_avatar_url": imgSrv.URL + "/neutral.bmp",
		"sad_avatar_url":     imgSrv.URL + "/sad.bmp",
	}
	setAvatarURLs(t, st.userID, urls["happy_avatar_url"], urls["neutral_avatar_url"], urls["sad_avatar_url"])
	pet := app.pet(st.cookie)
	if pet.Happy != urls["happy_avatar_url"] || pet.Neutral != urls["neutral_avatar_url"] || pet.Sad != urls["sad_avatar_url"] {
		t.Errorf("saved avatar URLs not returned: %+v", pet)
	}

	code, body := app.do("GET", "/api/sync/"+st.device+"/avatars/happy", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("device avatar = %d, want 200: %s", code, body)
	}
	if len(body) == 0 {
		t.Errorf("device avatar body is empty")
	}
}

// HP-06: daily/weekly/monthly 200 for earlier today; daily mood non-empty;
// both arrays contain today's daily object (README.md "Statistics").
func hp06(t *testing.T, app *testApp, st *hpState) {
	today := time.Now().UTC().Format("2006-01-02")

	if d := app.daily(st.cookie, today); d.AvgMood == "" {
		t.Errorf("daily avg_mood is empty for today")
	}
	week := decodeData[[]dailyStat](t, app.mustStatus(200, "GET", "/api/stat/weekly?date="+today, nil, st.cookie))
	if !containsStatDate(week, today) {
		t.Errorf("weekly response does not contain today's daily object")
	}
	month := decodeData[[]dailyStat](t, app.mustStatus(200, "GET", "/api/stat/monthly?date="+today, nil, st.cookie))
	if !containsStatDate(month, today) {
		t.Errorf("monthly response does not contain today's daily object")
	}
}

func containsStatDate(stats []dailyStat, date string) bool {
	for _, s := range stats {
		if ts, err := time.Parse(time.RFC3339, s.Date); err == nil && ts.UTC().Format("2006-01-02") == date {
			return true
		}
	}
	return false
}
