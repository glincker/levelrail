package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Serves a finite SSE body then EOF, so the follow loop ends without a real Ctrl+C.
func sseLogTestServer(t *testing.T, gotPath *string, rawBody string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("test ResponseWriter does not implement http.Flusher")
		}
		_, _ = fmt.Fprint(w, rawBody)
		flusher.Flush()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runFollowOnce turns reconnecting off, so a finite test stream ends the command.
func runFollowOnce(t *testing.T, args []string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if got := run("levelrail-cli-test", args, &out, &errb, noRetryEnv()); got != exitOK {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitOK, errb.String())
	}
	return out.String()
}

func noRetryEnv() func(string) (string, bool) {
	return func(k string) (string, bool) {
		if k == envLogFollowRetryWindow {
			return "0", true
		}
		return "", false
	}
}

func TestRun_AppsLogs_Follow_ReconnectsWithoutReplayThenGivesUp(t *testing.T) {
	oldBase, oldMax := logFollowBackoffBase, logFollowBackoffMax
	logFollowBackoffBase, logFollowBackoffMax = time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { logFollowBackoffBase, logFollowBackoffMax = oldBase, oldMax })

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls > 2 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"line":"one","stream":"stdout"}`+"\n\n")
		if calls == 2 {
			_, _ = fmt.Fprint(w, `data: {"line":"two","stream":"stdout"}`+"\n\n")
		}
	}))
	t.Cleanup(srv.Close)

	var out, errb bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "logs", "web", "--follow", "--api-url", srv.URL}, &out, &errb, envMap())
	if got == exitOK {
		t.Fatalf("exit = 0, want a failure once the app is gone (stderr=%q)", errb.String())
	}
	if out.String() != "stdout one\nstdout two\n" {
		t.Errorf("stdout = %q, want each line once", out.String())
	}
	if !strings.Contains(errb.String(), "reconnecting") {
		t.Errorf("stderr = %q, want a reconnect notice", errb.String())
	}
}

func TestRun_AppsLogs_Follow(t *testing.T) {
	var gotPath string
	srv := sseLogTestServer(t, &gotPath,
		`data: {"line":"starting up","stream":"stdout"}`+"\n\n"+
			`data: {"line":"boom","stream":"stderr"}`+"\n\n")

	stdout := runFollowOnce(t, []string{"apps", "logs", "web", "--follow", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web/logs/stream" {
		t.Errorf("path = %q, want /api/v1/apps/web/logs/stream", gotPath)
	}
	if !strings.Contains(stdout, "stdout starting up") {
		t.Errorf("stdout = %q, want the stdout line", stdout)
	}
	if !strings.Contains(stdout, "stderr boom") {
		t.Errorf("stdout = %q, want the stderr line", stdout)
	}
}

func TestRun_AppsLogs_Follow_Short(t *testing.T) {
	var gotPath string
	srv := sseLogTestServer(t, &gotPath, `data: {"line":"hi","stream":"stdout"}`+"\n\n")

	stdout := runFollowOnce(t, []string{"apps", "logs", "web", "-f", "--api-url", srv.URL})
	if !strings.Contains(stdout, "stdout hi") {
		t.Errorf("stdout = %q, want the streamed line", stdout)
	}
}

func TestRun_AppsLogs_Follow_JSON(t *testing.T) {
	var gotPath string
	srv := sseLogTestServer(t, &gotPath, `data: {"line":"hi","stream":"stdout"}`+"\n\n")

	stdout := runFollowOnce(t, []string{"apps", "logs", "web", "--follow", "--json", "--api-url", srv.URL})
	if !strings.Contains(stdout, `"line":"hi"`) || !strings.Contains(stdout, `"stream":"stdout"`) {
		t.Errorf("stdout = %q, want one JSON-Lines object per entry", stdout)
	}
}

func TestRun_AppsLogs_Follow_NotFound(t *testing.T) {
	srv := newJSONErrorServer(t, http.StatusNotFound, `{"error":"app not found"}`)

	stderr := runCLIExpectAPIError(t, []string{"apps", "logs", "missing", "--follow", "--api-url", srv.URL})
	if !strings.Contains(stderr, "app not found") {
		t.Errorf("stderr = %q, want the server's error message", stderr)
	}
}

func TestRun_AppsLogs_Follow_ConflictsWithFrom(t *testing.T) {
	var stdout, stderr strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "logs", "web", "--follow", "--from", "2026-01-01T00:00:00Z"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d", got, exitValidation)
	}
	if !strings.Contains(stderr.String(), "cannot be combined") {
		t.Errorf("stderr = %q, want a --follow/--from conflict error", stderr.String())
	}
}

func TestRun_AppsLogs_Follow_TailAndTimestamps(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"line":"hi","stream":"stdout","at":"2026-01-02T03:04:05.5Z"}`+"\n\n")
	}))
	t.Cleanup(srv.Close)

	stdout := runFollowOnce(t, []string{"apps", "logs", "web", "--follow", "--tail", "10", "--timestamps", "--api-url", srv.URL})
	if gotQuery != "tail=10" {
		t.Errorf("query = %q, want tail=10", gotQuery)
	}
	if stdout != "2026-01-02T03:04:05Z stdout hi\n" {
		t.Errorf("stdout = %q, want the line with its time", stdout)
	}
}

func TestRun_AppsLogs_Follow_ConflictsWithQuery(t *testing.T) {
	var stdout, stderr strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "logs", "web", "--follow", "--query", "[0]"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d", got, exitValidation)
	}
	if !strings.Contains(stderr.String(), "cannot be combined") {
		t.Errorf("stderr = %q, want a --follow/--query conflict error", stderr.String())
	}
}

func TestRun_AppsLogs_Follow_SinceThenLiveWithGrepAndLevel(t *testing.T) {
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	old, live := at.Format(time.RFC3339Nano), at.Add(time.Second).Format(time.RFC3339Nano)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/stream") {
			if got := r.URL.Query().Get("level"); got != "error" {
				t.Errorf("level = %q, want the filter sent to the server", got)
			}
			_, _ = fmt.Fprintf(w, `{"entries":[{"timestamp":%q,"stream":"stderr","message":"ERROR db down","level":"error"},{"timestamp":%q,"stream":"stderr","message":"ERROR cache down","level":"error"}]}`, old, old)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range [][2]string{{"ERROR db down", old}, {"ERROR cache down", old}, {"INFO db up", live}, {"ERROR db slow", live}} {
			_, _ = fmt.Fprintf(w, "data: {\"line\":%q,\"stream\":\"stderr\",\"at\":%q}\n\n", l[0], l[1])
		}
	}))
	t.Cleanup(srv.Close)

	stdout := runFollowOnce(t, []string{"apps", "logs", "web", "-f", "--since", "1h", "--grep", "db", "--level", "error", "--api-url", srv.URL})
	if want := "stderr ERROR db down\nstderr ERROR db slow\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}
