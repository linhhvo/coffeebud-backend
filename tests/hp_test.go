package tests

// HP-01..HP-06: one happy-path test per core flow, using the README status
// codes. All six share one app (router, DB, registered user) and run in order;
// each may reuse data from the previous one (test-plan.md "Happy-path tests").

import (
	"net/http"
	"testing"
)

type hpState struct {
	user   string
	pass   string
	userID string
	cookie *http.Cookie
	device string
}

func TestHappyPath(t *testing.T) {
	app := newTestApp(t)
	// Rebind the shared app to the running subtest so failures point at it.
	appFor := func(t *testing.T) *testApp {
		c := *app
		c.t = t
		return &c
	}
	st := &hpState{device: "DEV-HP"}

	t.Run("HP-01 register-login-validate-logout", func(t *testing.T) { hp01(t, appFor(t), st) })
	if t.Failed() {
		return
	}
	t.Run("HP-02 pair a device end-to-end", func(t *testing.T) { hp02(t, appFor(t), st) })
	if t.Failed() {
		return
	}
	t.Run("HP-03 sync activities mood history", func(t *testing.T) { hp03(t, appFor(t), st) })
	if t.Failed() {
		return
	}
	t.Run("HP-04 config change reaches the device", func(t *testing.T) { hp04(t, appFor(t), st) })
	if t.Failed() {
		return
	}
	t.Run("HP-05 avatar URLs and device fetch", func(t *testing.T) { hp05(t, appFor(t), st) })
	if t.Failed() {
		return
	}
	t.Run("HP-06 daily weekly monthly stats", func(t *testing.T) { hp06(t, appFor(t), st) })
}
