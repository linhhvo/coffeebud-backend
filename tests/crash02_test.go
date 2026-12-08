package tests

// CRASH-02: stop Postgres, make a normal request, restart. README.md "Common
// status codes": 500 is the likely database-problem code. Plan CRASH-02: the
// body must not leak SQL text, table names or driver details, and the server
// must recover after the restart.

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func dockerRun(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

func assertNoDBInternals(t *testing.T, body []byte) {
	t.Helper()
	lower := strings.ToLower(string(body))
	for _, leak := range []string{
		"select ", "insert ", "delete ", "relation ", "sqlstate",
		"pq:", "pgx", "postgres://", `"devices"`, `"users"`,
		"dial tcp", "connection refused", ":5432",
	} {
		if strings.Contains(lower, leak) {
			t.Errorf("DB error response leaks internals (%q): %s", leak, body)
		}
	}
}

func TestCRASH02_DatabaseDown(t *testing.T) {
	container := os.Getenv("TEST_DB_CONTAINER")
	if container == "" {
		t.Skip("set TEST_DB_CONTAINER to the Postgres container name to run CRASH-02")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker CLI not available")
	}

	app := newTestApp(t)
	_, cookie := app.newUser()
	app.mustStatus(200, "GET", "/api/devices", nil, cookie)

	dockerRun(t, "stop", "-t", "5", container)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = exec.CommandContext(ctx, "docker", "start", container).Run()
	})

	code, raw := app.do("GET", "/api/devices", nil, cookie)
	if code != 500 {
		t.Fatalf("GET /api/devices with Postgres stopped = %d, want 500: %s", code, raw)
	}
	assertNoDBInternals(t, raw)

	dockerRun(t, "start", container)

	deadline := time.Now().Add(90 * time.Second)
	for {
		code, raw = app.do("GET", "/api/devices", nil, cookie)
		if code == 200 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not recover after Postgres restart: %d %s", code, raw)
		}
		time.Sleep(500 * time.Millisecond)
	}
}
