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
