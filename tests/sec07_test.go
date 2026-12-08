package tests

// SEC-07: avatar path and URL handling. README.md "Pet Avatars": the presigned
// object key is <user_id>/<mood>.bmp, moods are happy/neutral/sad, and the
// device avatar endpoint fetches the saved image server-side. Plan SEC-07: no
// path traversal and no SSRF to internal/metadata addresses.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type presignResult struct {
	UploadURL string `json:"upload_url"`
	ObjectKey string `json:"object_key"`
}

func TestSEC07_AvatarPathsAndURLs(t *testing.T) {
	app := newTestApp(t)
	_, userID, cookie := app.newUserWithID()
	dev := app.newDeviceID()
	app.pairConfirmedDevice(cookie, dev)

	t.Run("presign key is <session user_id>/<mood>.bmp", func(t *testing.T) {
		for _, mood := range []string{"happy", "neutral", "sad"} {
			raw := app.mustStatus(200, "GET", "/api/pet/avatars/presign?mood="+mood, nil, cookie)
			p := decodeData[presignResult](t, raw)
			if want := userID + "/" + mood + ".bmp"; p.ObjectKey != want {
				t.Errorf("object_key = %q, want %q", p.ObjectKey, want)
			}
			if p.UploadURL == "" {
				t.Errorf("presign for %s returned no upload_url", mood)
			}
		}
	})

	t.Run("mood traversal cannot escape the user prefix", func(t *testing.T) {
		for _, mood := range []string{"../evil", "happy/../../evil", "..%2F..%2Fevil"} {
			code, raw := app.do("GET", "/api/pet/avatars/presign?mood="+url.QueryEscape(mood), nil, cookie)
			if code != http.StatusOK {
				continue // invalid mood status is an open question; a rejection is safe
			}
			p := decodeData[presignResult](t, raw)
			if strings.Contains(p.ObjectKey, "..") || !strings.HasPrefix(p.ObjectKey, userID+"/") {
				t.Errorf("presign for mood %q escaped the user prefix: %q", mood, p.ObjectKey)
			}
		}
	})

	t.Run("saved avatar URLs are not fetched from internal addresses", func(t *testing.T) {
		internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("INTERNAL-SECRET-DATA"))
		}))
		defer internal.Close()

		code, raw := app.do("POST", "/api/pet/avatars", jsonBody(map[string]string{
			"happy_avatar_url":   internal.URL + "/happy.bmp",
			"neutral_avatar_url": internal.URL + "/neutral.bmp",
			"sad_avatar_url":     internal.URL + "/sad.bmp",
		}), cookie)
		if code != http.StatusOK {
			if code == http.StatusBadRequest {
				return // non-R2 URLs refused at save time: the SSRF vector is closed
			}
			t.Fatalf("save avatar URLs = %d: %s", code, raw)
		}

		code, body := app.do("GET", "/api/sync/"+dev+"/avatars/happy", nil, nil)
		if strings.Contains(string(body), "INTERNAL-SECRET-DATA") {
			t.Fatalf("device avatar endpoint fetched an internal URL (status %d)", code)
		}
	})

	t.Run("file scheme cannot read local files", func(t *testing.T) {
		code, raw := app.do("POST", "/api/pet/avatars", jsonBody(map[string]string{
			"happy_avatar_url":   "file:///etc/passwd",
			"neutral_avatar_url": "https://example.com/neutral.bmp",
			"sad_avatar_url":     "https://example.com/sad.bmp",
		}), cookie)
		if code != http.StatusOK {
			if code == http.StatusBadRequest {
				return // scheme refused at save time: safe
			}
			t.Fatalf("save file:// avatar URL = %d: %s", code, raw)
		}

		code, body := app.do("GET", "/api/sync/"+dev+"/avatars/happy", nil, nil)
		if strings.Contains(string(body), "root:") {
			t.Fatalf("device avatar endpoint read a local file (status %d)", code)
		}
	})
}
