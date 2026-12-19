package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_PipelinesScopedRunControls(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/artifacts") {
			_, _ = w.Write([]byte(`[{"id":"a1","job":"build","size_bytes":3,"sha256":"abc"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","jobs":["b"]}`))
	}))
	defer srv.Close()

	for _, args := range [][]string{
		{"retry", "r1", "--instance", "--job", "b"},
		{"cancel", "r1", "--project", "p1", "--job", "b"},
		{"release", "r1", "--project", "p1"},
		{"artifacts", "r1", "--instance"},
	} {
		var stdout, stderr bytes.Buffer
		full := append([]string{"pipelines", "scoped"}, args...)
		if got := run("cli", append(full, "--api-url", srv.URL), &stdout, &stderr, envMap()); got != exitOK {
			t.Fatalf("%v: exit %d %q", args, got, stderr.String())
		}
	}
	want := []string{
		"POST /api/v1/instance/pipeline-runs/r1/jobs/b/retry",
		"POST /api/v1/projects/p1/scoped-pipeline-runs/r1/jobs/b/cancel",
		"POST /api/v1/projects/p1/scoped-pipeline-runs/r1/hold",
		"GET /api/v1/instance/pipeline-runs/r1/artifacts",
	}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %v", calls)
	}
}

func TestRun_PipelinesScopedLogsFollow(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/logs/stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"id\":1,\"job\":\"build\",\"line\":\"first\"}\n\ndata: {\"id\":2,\"job\":\"build\",\"line\":\"second\"}\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"r1","number":3,"status":"succeeded"}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"pipelines", "scoped", "logs", "r1", "--project", "p1", "-f", "--api-url", srv.URL}
	if got := run("cli", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit %d %q", got, stderr.String())
	}
	out := stdout.String()
	i, j := strings.Index(out, "[build] first"), strings.Index(out, "[build] second")
	if i < 0 || j < i {
		t.Fatalf("lines missing or out of order: %q", out)
	}
	if paths[0] != "/api/v1/projects/p1/scoped-pipeline-runs/r1/logs/stream" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestRun_PipelinesScopedLogsFollowNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"run not found"}`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	args := []string{"pipelines", "scoped", "logs", "nope", "--instance", "--follow", "--api-url", srv.URL}
	if got := run("cli", args, &stdout, &stderr, envMap()); got == exitOK {
		t.Fatalf("want failure, stdout %q", stdout.String())
	}
	if !strings.Contains(stderr.String()+stdout.String(), "not found") {
		t.Fatalf("no clear error: %q %q", stderr.String(), stdout.String())
	}
}
