package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func logsFollowServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var line string
		switch r.URL.Path {
		case "/api/v1/apps/web/logs/stream":
			line = "web says hi"
		case "/api/v1/apps/worker/logs/stream":
			line = "worker says hi"
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"stream":"stdout","line":"`+line+`"}`+"\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLogsFollow_MergesWithPrefixesAndSurvivesAFailedStream(t *testing.T) {
	srv := logsFollowServer(t)
	var out, errOut strings.Builder
	noRetry := func(k string) (string, bool) {
		if k == envLogFollowRetryWindow {
			return "0", true
		}
		return "", false
	}
	code := run("levelrail-cli", []string{"logs", "follow", "web", "worker", "gone", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, noRetry)
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %q", code, errOut.String())
	}
	for _, want := range []string{"web    | stdout web says hi", "worker | stdout worker says hi"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stdout missing %q: %q", want, out.String())
		}
	}
	if !strings.Contains(errOut.String(), "gone: log stream ended") {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestLogsFollow_CapsTheAppCount(t *testing.T) {
	var out, errOut strings.Builder
	capped := func(k string) (string, bool) {
		if k == envLogFollowMaxApps {
			return "1", true
		}
		return "", false
	}
	code := run("levelrail-cli", []string{"logs", "follow", "web", "worker", "--token", "t"}, &out, &errOut, capped)
	if code == exitOK || !strings.Contains(errOut.String(), envLogFollowMaxApps) {
		t.Fatalf("exit = %d, stderr = %q", code, errOut.String())
	}
}
