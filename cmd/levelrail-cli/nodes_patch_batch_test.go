package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_NodesPatchBatch(t *testing.T) {
	var started string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/patch/preview"):
			_, _ = w.Write([]byte(`{"node_id":"n1","preview_id":"p1","packages":[{"name":"openssl"}],"healthy_apps":["web"]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/nodes/patch-batch":
			body, _ := io.ReadAll(r.Body)
			started = string(body)
			_, _ = w.Write([]byte(`{"batch":{"id":"b1","status":"running","servers":[{"name":"worker","status":"pending"}]}}`))
		default:
			_, _ = w.Write([]byte(`{"batch":{"id":"b1","status":"stopped","servers":[{"name":"worker","status":"skipped","already_down":["old"]}]}}`))
		}
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "patch", "batch", "start", "n1", "--api-url", srv.URL})
	if started != "" || !strings.Contains(stdout, "healthy apps on this server: web") {
		t.Errorf("without --yes: started = %q, stdout = %q", started, stdout)
	}
	runCLIExpectOK(t, []string{"nodes", "patch", "batch", "start", "n1", "--yes", "--no-wait", "--api-url", srv.URL})
	if !strings.Contains(started, `"preview_id":"p1"`) {
		t.Errorf("start body = %q", started)
	}
	for _, verb := range []string{"status", "stop"} {
		stdout, _ = runCLIExpectOK(t, []string{"nodes", "patch", "batch", verb, "--api-url", srv.URL})
		if !strings.Contains(stdout, "apps already down before the update: old") {
			t.Errorf("%s stdout = %q", verb, stdout)
		}
	}
}

func TestRun_NodesPatchBatch_BothSpellings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"batch":{"id":"b1","status":"stopped"}}`))
	}))
	defer srv.Close()

	spaced, _ := runCLIExpectOK(t, []string{"nodes", "patch", "batch", "status", "--api-url", srv.URL})
	dashed, _ := runCLIExpectOK(t, []string{"nodes", "patch-batch", "status", "--api-url", srv.URL})
	if spaced != dashed || !strings.Contains(dashed, "b1  stopped") {
		t.Errorf("patch batch = %q, patch-batch = %q", spaced, dashed)
	}
}
