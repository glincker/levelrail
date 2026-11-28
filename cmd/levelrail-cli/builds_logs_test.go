package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

// holdOpenBuildsServer mimics the real control plane: the stage and deploy log
// SSE endpoints write their burst and then hold the connection open, except a
// stage request carrying once=1 which closes after the burst.
func holdOpenBuildsServer(t *testing.T, statuses ...string) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/builds/b1":
			i := int(calls.Add(1)) - 1
			if i >= len(statuses) {
				i = len(statuses) - 1
			}
			_, _ = w.Write([]byte(`{"id":"b1","app":"web","status":"` + statuses[i] + `"}`))
		case strings.HasSuffix(r.URL.Path, "/stages"):
			_, _ = w.Write([]byte(`{"stages":[{"stage":"install","status":"succeeded"},{"stage":"build","status":"succeeded"}]}`))
		case strings.HasSuffix(r.URL.Path, "/logs"):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: {\"line\":\"from %s\",\"stream\":\"stdout\"}\n\n", r.URL.Query().Get("stage")) //nolint:gosec // test server
			w.(http.Flusher).Flush()
			if r.URL.Query().Get("once") == "1" {
				return
			}
			select {
			case <-r.Context().Done():
			case <-release:
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	return srv
}

func runBuildsLogsBounded(t *testing.T, srv *httptest.Server, args ...string) (int, string) {
	t.Helper()
	type res struct {
		code int
		out  string
	}
	ch := make(chan res, 1)
	go func() {
		c, o := runBuildsLogsFor(t, srv, args...)
		ch <- res{c, o}
	}()
	select {
	case r := <-ch:
		return r.code, r.out
	case <-time.After(5 * time.Second):
		t.Fatal("builds logs did not exit")
		return 0, ""
	}
}

func TestBuildsLogsFinishedExitsAfterStageLines(t *testing.T) {
	srv := holdOpenBuildsServer(t, "succeeded")
	code, out := runBuildsLogsBounded(t, srv, "b1")
	if code != exitOK || !strings.Contains(out, "[install] from install") || !strings.Contains(out, "[build] from build") {
		t.Fatalf("code = %d out = %q", code, out)
	}
}

func TestBuildsLogsFinishedFailedExits5(t *testing.T) {
	srv := holdOpenBuildsServer(t, "failed")
	code, _ := runBuildsLogsBounded(t, srv, "b1")
	if code != exitDeployFailed {
		t.Fatalf("code = %d", code)
	}
}

func TestBuildsLogsFollowFinishedExitsPromptly(t *testing.T) {
	srv := holdOpenBuildsServer(t, "succeeded")
	code, out := runBuildsLogsBounded(t, srv, "-f", "b1")
	if code != exitOK || !strings.Contains(out, "from build") {
		t.Fatalf("code = %d out = %q", code, out)
	}
}

func TestBuildsLogsFollowRunningStopsAtTerminalStatus(t *testing.T) {
	srv := holdOpenBuildsServer(t, "running", "running", "failed")
	code, out := runBuildsLogsBounded(t, srv, "-f", "--poll-interval", "20ms", "b1")
	if code != exitDeployFailed || !strings.Contains(out, "from ") {
		t.Fatalf("code = %d out = %q", code, out)
	}
}

func TestBuildsLogsStageStateUnknownAndPartial(t *testing.T) {
	srv := buildsLogsServer(t, "succeeded", `{"stages":[{"stage":"install","status":"succeeded","cache":"miss","cache_state":"unknown"},{"stage":"build","status":"succeeded","cache_state":"partial"}]}`)
	defer srv.Close()
	_, out := runBuildsLogsFor(t, srv, "b1")
	if !strings.Contains(out, "== install (succeeded, cache unknown)") || !strings.Contains(out, "cache partial") || strings.Contains(out, "cache miss") {
		t.Fatalf("unexpected headers:\n%s", out)
	}
}

func TestBuildsLogsNoStageEventsDriverPrintsPlainLog(t *testing.T) {
	srv := buildsLogsServer(t, "succeeded", `{"driver":"classic","capabilities":{"stage_events":false},"stages":[{"stage":"build","status":"succeeded","cache_state":"hit"}]}`)
	defer srv.Close()
	_, out := runBuildsLogsFor(t, srv, "b1")
	if out != "plain line\n" {
		t.Fatalf("out = %q", out)
	}
}

func TestBuildsLogsStageOnFinishedBuildPrintsHeader(t *testing.T) {
	srv := buildsLogsServer(t, "succeeded", `{"stages":[{"stage":"build","status":"succeeded","cache_state":"partial"},{"stage":"push","status":"succeeded"}]}`)
	defer srv.Close()
	code, out := runBuildsLogsFor(t, srv, "--stage", "build", "b1")
	if code != exitOK {
		t.Fatalf("code = %d", code)
	}
	for _, want := range []string{"== build (succeeded, cache partial)", "[build] from build"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}
