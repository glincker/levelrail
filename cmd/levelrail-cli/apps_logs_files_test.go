package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppsLogFilesCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/apps/web/log-files/tail" && r.URL.Query().Get("path") == "/app/a.log" {
			_, _ = w.Write([]byte(`{"path":"/app/a.log","lines":["boom"]}`))
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/v1/apps/") {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"system and secret paths cannot be read as log files"}`))
	}))
	defer srv.Close()

	code, out, errOut := runCLI("apps", "log-files", "web", "--path", "/app/a.log", "--api-url", srv.URL, "--token", "t")
	if code != exitOK || strings.TrimSpace(out) != "boom" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	if code, _, errOut := runCLI("apps", "log-files", "web", "--path", "/proc/1/environ", "--api-url", srv.URL, "--token", "t"); code == exitOK || !strings.Contains(errOut, "cannot be read") {
		t.Fatalf("refusal: code %d err %q", code, errOut)
	}
	if got := newLogLines([]string{"a", "b"}, []string{"b", "c"}); !slices.Equal(got, []string{"c"}) {
		t.Errorf("new lines = %q", got)
	}
}

func TestAppsLogFilesFollowBacksOffOnRateLimit(t *testing.T) {
	old := logFileFollowInterval
	logFileFollowInterval = time.Millisecond
	t.Cleanup(func() { logFileFollowInterval = old })
	t.Setenv(envRetryMax, "0")
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/log-files/tail" {
			http.NotFound(w, r)
			return
		}
		polls++
		switch polls {
		case 1:
			_, _ = w.Write([]byte(`{"path":"/app/a.log","lines":["one"]}`))
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limit exceeded"}`))
		case 3:
			_, _ = w.Write([]byte(`{"path":"/app/a.log","lines":["one","two"]}`))
		default:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"gone"}`))
		}
	}))
	defer srv.Close()

	code, out, _ := runCLI("apps", "log-files", "web", "--path", "/app/a.log", "--follow", "--api-url", srv.URL, "--token", "t")
	if code == exitOK || out != "one\ntwo\n" {
		t.Fatalf("code %d out %q, want both lines, then the refusal", code, out)
	}
	limited := &apiclient.APIError{StatusCode: http.StatusTooManyRequests}
	if d, ok := logFileBackoff(4*time.Second, limited); !ok || d != 8*time.Second {
		t.Errorf("backoff = %v, %v, want 8s", d, ok)
	}
	limited.RetryAfter = 30 * time.Second
	if d, _ := logFileBackoff(4*time.Second, limited); d != 30*time.Second {
		t.Errorf("backoff = %v, want Retry-After", d)
	}
}
