package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsPurge_ReportsDNSFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"purged","dns_failed":["a.example.com"]}`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	args := []string{"apps", "purge", "web", "--confirm", "web", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
	}
	if !strings.Contains(stderr.String(), "a.example.com") {
		t.Errorf("stderr = %q, want the failed domain", stderr.String())
	}
	stdout.Reset()
	if got := run("levelrail-cli-test", append(args, "--json"), &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("json exit = %d", got)
	}
	if !strings.Contains(stdout.String(), `"dns_failed":["a.example.com"]`) {
		t.Errorf("stdout = %q, want dns_failed", stdout.String())
	}
}
