package tests

// BEH-05: device avatar endpoint contract. README.md "GET
// /api/sync/:deviceId/avatars/:mood": 400 for an invalid mood, 404 for an
// unknown device, 500 for a database problem, 503 when the image cannot be
// fetched from storage, and 200 with the binary body on success.

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
)

func TestBEH05_DeviceAvatarEndpoint(t *testing.T) {
	app := newTestApp(t)
	_, _, cookie := app.newUserWithID()
	dev := app.newDeviceID()
	app.pairConfirmedDevice(cookie, dev)

	// Storage stand-in: normal paths serve a known bitmap, /missing.bmp fails
	// so the server-side fetch has to map to 503.
	want := []byte("BM-beh05-avatar-bytes")
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.bmp" {
			http.Error(w, "storage down", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(want)
	}))
	defer storage.Close()

	app.mustStatus(200, "POST", "/api/pet/avatars", jsonBody(map[string]string{
		"happy_avatar_url":   storage.URL + "/happy.bmp",
		"neutral_avatar_url": storage.URL + "/neutral.bmp",
		"sad_avatar_url":     storage.URL + "/sad.bmp",
	}), cookie)

	t.Run("invalid mood is 400", func(t *testing.T) {
		if code, raw := app.do("GET", "/api/sync/"+dev+"/avatars/purple", nil, nil); code != http.StatusBadRequest {
			t.Errorf("invalid mood = %d, want 400: %s", code, raw)
		}
	})

	t.Run("unknown or unassigned device is 404", func(t *testing.T) {
		unknown := app.newDeviceID()
		if code, raw := app.do("GET", "/api/sync/"+unknown+"/avatars/happy", nil, nil); code != http.StatusNotFound {
			t.Errorf("unknown device = %d, want 404: %s", code, raw)
		}
		// A device that exists but has not been paired has no pet.
		unpaired := app.newDeviceID()
		app.mustStatus(202, "POST", "/api/sync/"+unpaired, nil, nil)
		if code, raw := app.do("GET", "/api/sync/"+unpaired+"/avatars/happy", nil, nil); code != http.StatusNotFound {
			t.Errorf("unpaired device = %d, want 404: %s", code, raw)
		}
	})

	t.Run("success returns the binary intact", func(t *testing.T) {
		code, body := app.do("GET", "/api/sync/"+dev+"/avatars/happy", nil, nil)
		if code != http.StatusOK {
			t.Fatalf("avatar = %d, want 200: %s", code, body)
		}
		if !bytes.Equal(body, want) {
			t.Errorf("avatar body = %q, want %q", body, want)
		}
	})

	t.Run("storage failure is 503", func(t *testing.T) {
		app.mustStatus(200, "POST", "/api/pet/avatars", jsonBody(map[string]string{
			"happy_avatar_url":   storage.URL + "/happy.bmp",
			"neutral_avatar_url": storage.URL + "/neutral.bmp",
			"sad_avatar_url":     storage.URL + "/missing.bmp",
		}), cookie)
		if code, raw := app.do("GET", "/api/sync/"+dev+"/avatars/sad", nil, nil); code != http.StatusServiceUnavailable {
			t.Errorf("unreachable stored image = %d, want 503: %s", code, raw)
		}
	})

	// Database failure last, because it stops Postgres. Same container switch
	// as CRASH-02; the avatar endpoint must map the lookup error to 500.
	t.Run("database error is 500", func(t *testing.T) {
		container := os.Getenv("TEST_DB_CONTAINER")
		if container == "" {
			t.Skip("set TEST_DB_CONTAINER to the Postgres container name to run the 500 case")
		}
		if _, err := exec.LookPath("docker"); err != nil {
			t.Skip("docker CLI not available")
		}
		dockerRun(t, "stop", "-t", "5", container)
		t.Cleanup(func() { dockerRun(t, "start", container) })

		code, raw := app.do("GET", "/api/sync/"+dev+"/avatars/happy", nil, nil)
		if code != http.StatusInternalServerError {
			t.Errorf("avatar with Postgres stopped = %d, want 500: %s", code, raw)
		}
		assertNoDBInternals(t, raw)
	})
}
