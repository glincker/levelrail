package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_PipelinesTests(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/tests/7") {
			_, _ = w.Write([]byte(`{"test":{"id":7,"job":"t","name":"breaks"},"total":1,"results":[{"run_number":2,"ref":"main","commit_sha":"abc","status":"failed","mixed":true}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"total":3,"tests":[{"id":7,"job":"t","name":"bre\u001baks","runs":2,"failed":1,"last_status":"failed","newly_failing":true,"last_pass_run_number":1}]}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("cli", []string{"pipelines", "tests", "web", "ci", "--new-failures", "--ref", "main", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("list: exit %d %q", got, stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, "bre aks") || !strings.Contains(out, "passed in run #1") || !strings.Contains(out, "--offset 1") {
		t.Errorf("list stdout = %q", out)
	}
	stdout.Reset()
	if got := run("cli", []string{"pipelines", "tests", "web", "ci", "--test", "7", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("detail: exit %d %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "failed (mixed)") {
		t.Errorf("detail stdout = %q", stdout.String())
	}
	if got := run("cli", []string{"pipelines", "tests", "web", "ci", "--flaky", "--new-failures", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitUsage {
		t.Errorf("exclusive flags: exit %d", got)
	}
	want := "/api/v1/apps/web/pipelines/ci/tests?filter=new_failures&ref=main|/api/v1/apps/web/pipelines/ci/tests/7"
	if strings.Join(calls, "|") != want {
		t.Fatalf("calls = %v", calls)
	}
}
