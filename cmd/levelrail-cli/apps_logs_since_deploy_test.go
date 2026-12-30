package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsLogsSinceDeploy(t *testing.T) {
	var from string
	deploys := `[{"id":"d1","status":"succeeded","started_at":"2026-01-02T03:04:05Z"}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/v1/instance"):
			http.NotFound(w, r)
		case strings.Contains(r.URL.Path, "deploy"):
			_, _ = w.Write([]byte(deploys))
		default:
			from = r.URL.Query().Get("from")
			_, _ = w.Write([]byte(`{"entries":[]}`))
		}
	}))
	t.Cleanup(srv.Close)
	run := func(extra ...string) (int, string) {
		code, _, errOut := runCLI(append([]string{"apps", "logs", "web", "--api-url", srv.URL, "--token", "t", "--since-deploy"}, extra...)...)
		return code, errOut
	}

	if code, errOut := run(); code != exitOK || !strings.HasPrefix(from, "2026-01-02T03:04:05") {
		t.Fatalf("code %d from %q err %q", code, from, errOut)
	}
	for _, flag := range []string{"--since=1h", "--from=2026-01-01T00:00:00Z"} {
		if code, errOut := run(flag); code == exitOK || !strings.Contains(errOut, "--since-deploy cannot") {
			t.Fatalf("%s: code %d err %q", flag, code, errOut)
		}
	}
	deploys = `[]`
	if code, errOut := run(); code == exitOK || !strings.Contains(errOut, "no successful deploy") {
		t.Fatalf("no deploy: code %d err %q", code, errOut)
	}
}
