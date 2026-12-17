package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_PipelinesRetryAndJobCancel(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"retrying","jobs":["b","c"]}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("cli", []string{"pipelines", "retry", "web", "r1", "--api-url", srv.URL, "--job", "b"}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("retry job: exit %d %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "retrying: b, c") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if got := run("cli", []string{"pipelines", "retry", "web", "r1", "--api-url", srv.URL, "--failed"}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("retry failed: exit %d %q", got, stderr.String())
	}
	if got := run("cli", []string{"pipelines", "cancel", "web", "r1", "--api-url", srv.URL, "--job", "b"}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("cancel job: exit %d %q", got, stderr.String())
	}
	want := []string{
		"POST /api/v1/apps/web/pipeline-runs/r1/jobs/b/retry?",
		"POST /api/v1/apps/web/pipeline-runs/r1/rerun?failed=true",
		"POST /api/v1/apps/web/pipeline-runs/r1/jobs/b/cancel?",
	}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %v", calls)
	}
	if got := run("cli", []string{"pipelines", "retry", "web", "r1", "--api-url", srv.URL, "--failed", "--job", "b"}, &stdout, &stderr, envMap()); got != exitUsage {
		t.Errorf("both flags: exit %d", got)
	}
}

func TestRunRefArgs(t *testing.T) {
	for ref, want := range map[string]string{"web": "web", "@instance": "--instance", "@project:p1": "--project p1"} {
		if got := runRefArgs(ref); got != want {
			t.Errorf("runRefArgs(%q) = %q, want %q", ref, got, want)
		}
	}
}
