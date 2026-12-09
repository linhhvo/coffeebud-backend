package tests

// Shared harness for the CRASH-* suite. Spec: README.md; plan: test-plan.md.
// Run with: go test -race ./...
//
// newTestRouter is the only seam to the app under test. It builds the real Gin
// router against a disposable Postgres.

import (
	"bytes"
	"coffee-bud/internal/server"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
)

// newTestRouter returns the real Gin router configured against a disposable
// Postgres and the env the app needs (JWT_SECRET, ALLOWED_ORIGIN, R2_* ...).
// Each call must build a fresh app instance with its own in-memory session
// store, sharing one database, so SEC-02 can simulate a restart. The handler
// connects to the DB whose container is TEST_DB_CONTAINER.
func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("R2_ASSET_URL", "https://coffeebud-assets.linhvo.me/")
	return server.NewRouter(openTestDB(t))
}

// README.md "Response format": every JSON body is {code,success,data,error}.
type apiResponse struct {
	Code    int             `json:"code"`
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   string          `json:"error"`
}

type device struct {
	DeviceID     string  `json:"device_id"`
	UserID       string  `json:"user_id"`
	Status       string  `json:"status"`
	BatteryLevel int     `json:"battery_level"`
	LastSyncTime *string `json:"last_sync_time"`
	PairedTime   *string `json:"paired_time"`
}

type activity struct {
	DeviceID          string `json:"device_id"`
	UserID            string `json:"user_id"`
	Type              string `json:"type"`
	Timestamp         string `json:"timestamp"`
	IntervalSinceLast int    `json:"interval_since_last"`
}

type habitConfig struct {
	UserID        string `json:"user_id"`
	WaterInterval int    `json:"water_interval"`
	CoffeeLimit   int    `json:"coffee_limit"`
	BreakInterval int    `json:"break_interval"`
	WakeupTime    string `json:"wakeup_time"`
	SleepTime     string `json:"sleep_time"`
	Timezone      string `json:"timezone"`
}

type petAvatars struct {
	UserID   string `json:"user_id"`
	DeviceID string `json:"device_id"`
	Happy    string `json:"happy_avatar_url"`
	Neutral  string `json:"neutral_avatar_url"`
	Sad      string `json:"sad_avatar_url"`
}

type dailyStat struct {
	Date             string   `json:"date"`
	TotalCoffee      int      `json:"total_coffee"`
	AvgBreakInterval *float64 `json:"avg_break_interval"`
	AvgWaterInterval *float64 `json:"avg_water_interval"`
	AvgMood          string   `json:"avg_mood"`
}

type testApp struct {
	t      *testing.T
	srv    *httptest.Server
	client *http.Client
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	srv := httptest.NewServer(newTestRouter(t))
	t.Cleanup(srv.Close)
	return &testApp{t: t, srv: srv, client: &http.Client{Timeout: 30 * time.Second}}
}

func (a *testApp) request(method, path string, body []byte, cookie *http.Cookie) (*http.Response, []byte, error) {
	return a.requestWith(method, path, body, cookie, nil)
}

func (a *testApp) requestWith(method, path string, body []byte, cookie *http.Cookie, headers map[string]string) (*http.Response, []byte, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, a.srv.URL+path, r)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, err
	}
	return resp, raw, nil
}

func (a *testApp) doWith(method, path string, body []byte, cookie *http.Cookie, headers map[string]string) (int, []byte, http.Header) {
	a.t.Helper()
	resp, raw, err := a.requestWith(method, path, body, cookie, headers)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp.StatusCode, raw, resp.Header
}

func (a *testApp) try(method, path string, body []byte, cookie *http.Cookie) (int, []byte, error) {
	resp, raw, err := a.request(method, path, body, cookie)
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, raw, nil
}

func (a *testApp) do(method, path string, body []byte, cookie *http.Cookie) (int, []byte) {
	a.t.Helper()
	code, raw, err := a.try(method, path, body, cookie)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	return code, raw
}

func (a *testApp) mustStatus(want int, method, path string, body []byte, cookie *http.Cookie) []byte {
	a.t.Helper()
	code, raw := a.do(method, path, body, cookie)
	if code != want {
		a.t.Fatalf("setup: %s %s = %d, want %d: %s", method, path, code, want, raw)
	}
	return raw
}

func decodeData[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var resp apiResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("response is not the JSON wrapper: %v: %s", err, raw)
	}
	var v T
	if len(resp.Data) > 0 && string(resp.Data) != "null" {
		if err := json.Unmarshal(resp.Data, &v); err != nil {
			t.Fatalf("data is not the expected shape: %v: %s", err, resp.Data)
		}
	}
	return v
}

var testSeq uint64

func uniqueID(prefix string) string {
	n := atomic.AddUint64(&testSeq, 1)
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano(), n)
}

// newUser registers and logs in a fresh user, returning the username and
// session cookie. README.md "Auth": register 201, login 200 sets the cookie.
func (a *testApp) newUser() (string, *http.Cookie) {
	username, _, cookie := a.newUserWithID()
	return username, cookie
}

// newUserWithID also returns the server-generated user_id from the register
// response (README.md "POST /api/auth/register" example).
func (a *testApp) newUserWithID() (string, string, *http.Cookie) {
	a.t.Helper()
	username := uniqueID("sec-user")
	password := "pw-" + username
	raw := a.mustStatus(201, "POST", "/api/auth/register", jsonBody(map[string]string{
		"username": username,
		"password": password,
	}), nil)
	userID := decodeData[struct {
		UserID string `json:"user_id"`
	}](a.t, raw).UserID
	if userID == "" {
		a.t.Fatalf("register returned no user_id: %s", raw)
	}
	cookie, status, raw := a.loginAs(username, password)
	if status != 200 || cookie == nil {
		a.t.Fatalf("login = %d, want 200 with a cookie: %s", status, raw)
	}
	return username, userID, cookie
}

func (a *testApp) loginAs(username, password string) (*http.Cookie, int, []byte) {
	a.t.Helper()
	resp, raw, err := a.request("POST", "/api/auth/login", jsonBody(map[string]string{
		"username": username,
		"password": password,
	}), nil)
	if err != nil {
		a.t.Fatalf("login: %v", err)
	}
	for _, c := range resp.Cookies() {
		if c.Value != "" {
			return c, resp.StatusCode, raw
		}
	}
	return nil, resp.StatusCode, raw
}

func jsonBody(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// cookieName mirrors README.md "COOKIE_NAME": the session cookie name comes
// from the environment, with the documented default.
func cookieName() string {
	if n := os.Getenv("COOKIE_NAME"); n != "" {
		return n
	}
	return "coffeebud_session"
}

func (a *testApp) newDeviceID() string {
	return uniqueID("CRASH-DEV")
}

// pairConfirmedDevice follows the three documented pairing steps (README.md
// "Pairing flow"): announce 202, web pair 200 pending, device confirm 201.
func (a *testApp) pairConfirmedDevice(cookie *http.Cookie, deviceID string) {
	a.t.Helper()
	a.mustStatus(202, "POST", "/api/sync/"+deviceID, nil, nil)
	a.mustStatus(200, "POST", "/api/devices/pair/"+deviceID, nil, cookie)
	a.mustStatus(201, "POST", "/api/sync/"+deviceID+"?battery=50", nil, nil)
}

func (a *testApp) devices(cookie *http.Cookie) []device {
	a.t.Helper()
	return decodeData[[]device](a.t, a.mustStatus(200, "GET", "/api/devices", nil, cookie))
}

func (a *testApp) activities(cookie *http.Cookie) []activity {
	a.t.Helper()
	return decodeData[[]activity](a.t, a.mustStatus(200, "GET", "/api/activities", nil, cookie))
}

func (a *testApp) config(cookie *http.Cookie) habitConfig {
	a.t.Helper()
	return decodeData[habitConfig](a.t, a.mustStatus(200, "GET", "/api/configs", nil, cookie))
}

func (a *testApp) pet(cookie *http.Cookie) petAvatars {
	a.t.Helper()
	return decodeData[petAvatars](a.t, a.mustStatus(200, "GET", "/api/pet/avatars", nil, cookie))
}

// setAvatarURLs seeds custom avatar URLs directly: the save endpoint only
// accepts URLs under the R2 asset host, so a local test server cannot be set
// through the API.
func setAvatarURLs(t *testing.T, userID, happy, neutral, sad string) {
	t.Helper()
	db := openTestDB(t)
	if _, err := db.Exec(
		"UPDATE pet_states SET happy_avatar_url=$1, neutral_avatar_url=$2, sad_avatar_url=$3 WHERE user_id=$4",
		happy, neutral, sad, userID,
	); err != nil {
		t.Fatalf("seed avatar urls: %v", err)
	}
}

func (a *testApp) daily(cookie *http.Cookie, date string) dailyStat {
	a.t.Helper()
	return decodeData[dailyStat](a.t, a.mustStatus(200, "GET", "/api/stat/daily?date="+date, nil, cookie))
}

func batteryOf(devs []device, id string) int {
	for _, d := range devs {
		if d.DeviceID == id {
			return d.BatteryLevel
		}
	}
	return -1
}

// openTestDB is a direct database handle for the few checks and fixtures the
// HTTP API cannot express (pet_mood_history, custom avatar URLs). It uses the
// app's already-linked Postgres driver, so no test dependency is added. The app
// and this handle must share the same DSN (TEST_DATABASE_URL, else DATABASE_URL).
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Fatalf("DATABASE_URL (or TEST_DATABASE_URL) is required for the pet_mood_history read")
	}
	var lastErr error
	for _, driver := range []string{"pgx", "postgres"} {
		db, err := sql.Open(driver, dsn)
		if err != nil {
			lastErr = err
			continue
		}
		if err := db.Ping(); err != nil {
			lastErr = err
			db.Close()
			continue
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	t.Fatalf("cannot connect to test Postgres: %v", lastErr)
	return nil
}
