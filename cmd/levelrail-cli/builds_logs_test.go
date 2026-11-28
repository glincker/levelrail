package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func buildsLogsServer(t *testing.T, status, stages string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/builds/b1":
			_, _ = w.Write([]byte(`{"id":"b1","app":"web","status":"` + status + `"}`))
		case strings.HasSuffix(r.URL.Path, "/stages"):
			_, _ = w.Write([]byte(stages))
		case strings.HasSuffix(r.URL.Path, "/logs/download"):
			_, _ = w.Write([]byte("plain line\n"))
		case strings.HasSuffix(r.URL.Path, "/logs"):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: {\"line\":\"from %s\",\"stream\":\"stdout\"}\n\n", r.URL.Query().Get("stage")) //nolint:gosec // test server, plain text stream
		default:
			http.NotFound(w, r)
		}
	}))
}

func runBuildsLogsFor(t *testing.T, srv *httptest.Server, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := runBuilds("levelrail-cli", append([]string{"logs", "--api-url", srv.URL, "--token", "t"}, args...), &out, &errb, env)
	return code, out.String()
}

func TestBuildsLogsResolvesApp(t *testing.T) {
	srv := buildsLogsServer(t, "succeeded", `{"stages":[{"stage":"install","status":"succeeded","cache":"hit"},{"stage":"build","status":"succeeded"}]}`)
	defer srv.Close()
	code, out := runBuildsLogsFor(t, srv, "b1")
	if code != exitOK {
		t.Fatalf("code = %d", code)
	}
	for _, want := range []string{"[install] from install", "cache hit", "[build] from build", "cache unknown"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "cache miss") {
		t.Fatalf("unknown cache printed as miss:\n%s", out)
	}
}

func TestBuildsLogsNoStagesAndFailedExit(t *testing.T) {
	srv := buildsLogsServer(t, "failed", `{"stages":[]}`)
	defer srv.Close()
	code, out := runBuildsLogsFor(t, srv, "b1")
	if out != "plain line\n" || code != exitDeployFailed {
		t.Fatalf("code = %d out = %q", code, out)
	}
	code, out = runBuildsLogsFor(t, srv, "--stage", "build", "b1")
	if out != "from build\n" || code != exitDeployFailed {
		t.Fatalf("stage code = %d out = %q", code, out)
	}
}
