package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRunScanExceptionsExport(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.RequestURI()
		_, _ = w.Write([]byte(`{"@context":"https://openvex.dev/ns/v0.2.0","statements":[]}`))
	}))
	t.Cleanup(srv.Close)

	var stdout, stderr bytes.Buffer
	code := runScanExceptionsExport("levelrail-cli-test", []string{"web", "--status", "not_affected", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if code != exitOK || !strings.Contains(stdout.String(), `"@context"`) {
		t.Fatalf("export: %d %q %q", code, stdout.String(), stderr.String())
	}
	if seen != "/api/v1/apps/web/supply-chain/vex?status=not_affected" {
		t.Fatalf("request = %s", seen)
	}
}
