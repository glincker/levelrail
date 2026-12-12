package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_PipelinesFixRequest(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"run_id":"r1","number":3,"pipeline":"ci","job":"t","step":"build","commit_sha":"abc","log_tail":["a","b"],"definition":"x","known_fixes":[],"created_at":"now"}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"pipelines", "fix-request", "web", "r1", "--api-url", srv.URL},
		{"pipelines", "fix-request", "web", "r1", "--api-url", srv.URL, "--show"},
	} {
		if got := run("cli", args, &stdout, &stderr, envMap()); got != exitOK {
			t.Fatalf("%v: exit %d %q", args, got, stderr.String())
		}
	}
	if !strings.Contains(stdout.String(), "failed at job t step build") || !strings.Contains(stdout.String(), "2 log lines") {
		t.Errorf("stdout = %q", stdout.String())
	}
	want := "POST /api/v1/apps/web/pipeline-runs/r1/fix-request|GET /api/v1/apps/web/pipeline-runs/r1/fix-request"
	if strings.Join(calls, "|") != want {
		t.Fatalf("calls = %v", calls)
	}
}
