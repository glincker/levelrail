package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSandboxFailedWaitShowsBuildError(t *testing.T) {
	old := sandboxPollInterval
	sandboxPollInterval = time.Millisecond
	t.Cleanup(func() { sandboxPollInterval = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/apps/web-try/deploys/latest":
			_, _ = w.Write([]byte(`{"id":"dep_1","status":"failed","error":"npm ci failed\nexit status 1"}`))
		case strings.HasPrefix(r.URL.Path, "/api/v1/apps/"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
		default:
			_, _ = w.Write([]byte(`{"id":"sbx_1","name":"try","status":"failed","apps":["web-try","api-try"]}`))
		}
	}))
	t.Cleanup(srv.Close)

	code, stdout, stderr := runSandboxCLI("create", "--app", "web", "--ref", "main", "--wait", "--json", "--api-url", srv.URL)
	if code != exitDeployFailed {
		t.Fatalf("exit = %d, want %d (stderr=%q)", code, exitDeployFailed, stderr)
	}
	for _, want := range []string{"web-try: npm ci failed\n  exit status 1", "apps deploys list api-try"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	}
	if strings.Contains(stderr, "apps deploys list web-try") || strings.Count(stdout, `"id"`) != 1 {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}
}

func TestSandboxFailureCleansServerText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"dep_1","status":"failed","error":"one\u001b[2J\r\ntwo\u0007"}`))
	}))
	t.Cleanup(srv.Close)

	var out strings.Builder
	printSandboxFailure(context.Background(), &out, "lr", NewClient(srv.URL, ""), sandboxResource{ID: "sbx\x1b[31m_1", Apps: []string{"web", "bad\x1b]0;x\x07"}})
	if want := "sandbox sbx_1 failed\nweb: one\n  two\nbad: see the build errors with: lr apps deploys list bad\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}
