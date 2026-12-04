package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsTracingOnSendsChoicesAndReportsSpans(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, path, body = r.Method, r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"app":"web","enabled":true,"runtime":"deno","runtime_source":"chosen","vars":[{"name":"OTEL_DENO","value":"true","state":"added"}],"redeploy":{"state":"started","deploy_id":"d1"},"spans":{"arrived":false,"since":"2026-01-01T00:00:00Z"}}`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"apps", "tracing", "on", "web", "--runtime", "deno", "--confirm", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if method != http.MethodPost || path != "/api/v1/apps/web/tracing/switch" || !strings.Contains(body, `"runtime":"deno"`) || !strings.Contains(body, `"confirm":true`) {
		t.Fatalf("request %s %s %s", method, path, body)
	}
	for _, want := range []string{"OTEL_DENO", "redeploy started d1", "spans: none yet"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output missing %q:\n%s", want, stdout.String())
		}
	}
}
