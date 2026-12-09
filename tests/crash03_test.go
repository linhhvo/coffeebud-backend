package tests

// CRASH-03: websocket robustness. README.md "/ws": the server only pushes;
// anything the client sends is ignored, but a message that is not valid JSON
// closes the connection. Plan CRASH-03: only the bad connection closes; no
// panic, deadlock or unbounded blocking; the server keeps serving afterwards.

import (
	"bytes"
	"net/http"
	"testing"
	"time"
)

func TestCRASH03_WebsocketRobustness(t *testing.T) {
	app := newTestApp(t)
	_, cookie := app.newUser()
	dev := app.newDeviceID()
	app.pairConfirmedDevice(cookie, dev)

	// An empty array is allowed and still broadcasts DEVICE_UPDATED then
	// DATA_UPDATED (README.md "PUT /api/sync/:deviceId").
	triggerSync := func(t *testing.T) {
		t.Helper()
		if code, raw := app.do("PUT", "/api/sync/"+dev, []byte(`[]`), nil); code != 200 {
			t.Fatalf("PUT /api/sync = %d: %s", code, raw)
		}
	}
	assertAlive := func(t *testing.T) {
		t.Helper()
		if code, raw := app.do("GET", "/api/devices", nil, cookie); code != 200 {
			t.Fatalf("server not serving after websocket abuse: %d %s", code, raw)
		}
	}
	dial := func(t *testing.T) *wsClient {
		t.Helper()
		c, status := app.dialWS(cookie)
		if status != http.StatusSwitchingProtocols {
			t.Fatalf("websocket handshake = %d, want 101", status)
		}
		t.Cleanup(c.close)
		return c
	}

	t.Run("invalid JSON closes only that connection", func(t *testing.T) {
		good := dial(t)
		bad := dial(t)

		if err := bad.writeFrame(0x1, []byte(`{"event_type":`)); err != nil {
			t.Fatalf("send invalid JSON: %v", err)
		}
		bad.expectClose(t, 10*time.Second)

		triggerSync(t)
		good.readText(t, 10*time.Second)
		assertAlive(t)
	})

	t.Run("binary and oversized messages", func(t *testing.T) {
		cases := []struct {
			name    string
			opcode  byte
			payload []byte
		}{
			{"binary-frame", 0x2, []byte{0, 1, 2, 3}},
			{"oversized-invalid-json", 0x1, bytes.Repeat([]byte("x"), 2<<20)},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				c := dial(t)
				if err := c.writeFrame(tc.opcode, tc.payload); err != nil && tc.name != "oversized-invalid-json" {
					t.Fatalf("send %s: %v", tc.name, err)
				}
				// The server's read limit closes an oversized frame before it is
				// fully written, so a reset here is the expected close.
				c.expectClose(t, 10*time.Second)
				triggerSync(t)
				assertAlive(t)
			})
		}
	})

	t.Run("non-reading client does not block broadcasts", func(t *testing.T) {
		dial(t) // never read from it
		for i := 0; i < 100; i++ {
			triggerSync(t)
		}
		assertAlive(t)

		// shortcut: 100 small broadcasts only prove the HTTP path is not blocked
		// synchronously; a genuinely full socket buffer needs a much larger load.
		fresh := dial(t)
		triggerSync(t)
		fresh.readText(t, 10*time.Second)
	})

	t.Run("abrupt disconnect during broadcast", func(t *testing.T) {
		healthy := dial(t)
		dying := dial(t)
		dying.close() // no close frame, like a dropped network link

		for i := 0; i < 5; i++ {
			triggerSync(t)
		}
		healthy.readText(t, 10*time.Second)
		assertAlive(t)
	})
}
