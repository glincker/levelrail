package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_NodesAddressesExitsTwoOnConflict(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"addresses":[{"address":"10.0.0.1","conflict":true},{"address":"10.0.0.2"}],"ports":[]}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"nodes", "addresses", "--conflicts", "--api-url", srv.URL}, &stdout, &stderr, envMap())

	if got != 2 {
		t.Fatalf("exit = %d, want 2 (stderr=%q)", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "10.0.0.1") || strings.Contains(stdout.String(), "10.0.0.2") {
		t.Errorf("stdout = %q, want only the conflicting address", stdout.String())
	}
}
