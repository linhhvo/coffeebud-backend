package tests

// BEH-03: stats input contract. README.md "Statistics" response codes: missing
// or malformed date -> 400; not logged in -> 401.

import (
	"net/http"
	"testing"
)

func TestBEH03_StatsInputContract(t *testing.T) {
	app := newTestApp(t)
	_, _, cookie := app.newUserWithID()

	for _, ep := range []string{"daily", "weekly", "monthly"} {
		t.Run(ep+"/missing-date", func(t *testing.T) {
			if code, raw := app.do("GET", "/api/stat/"+ep, nil, cookie); code != http.StatusBadRequest {
				t.Errorf("%s without date = %d, want 400: %s", ep, code, raw)
			}
		})
		t.Run(ep+"/malformed-date", func(t *testing.T) {
			if code, raw := app.do("GET", "/api/stat/"+ep+"?date=not-a-date", nil, cookie); code != http.StatusBadRequest {
				t.Errorf("%s with a malformed date = %d, want 400: %s", ep, code, raw)
			}
		})
		t.Run(ep+"/no-auth", func(t *testing.T) {
			if code, raw := app.do("GET", "/api/stat/"+ep+"?date=2020-01-01", nil, nil); code != http.StatusUnauthorized {
				t.Errorf("%s unauthenticated = %d, want 401: %s", ep, code, raw)
			}
		})
	}
}
