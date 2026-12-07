package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupsHealthPrintsPosture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/backups/health":
			_, _ = w.Write([]byte(`{"resources":[{"kind":"database","resource_name":"pg","state":"healthy"}],"targets":[],"encryption":{"enabled":true,"codec":"zstd-age"}}`))
		case "/api/v1/backups/posture":
			_, _ = w.Write([]byte(`{"summary":{"total":1,"ok":0,"over_target":1},"resources":[{"kind":"database","name":"pg","state":"over_target","rpo_seconds":7200,"rto_seconds":90,"target_rpo_seconds":3600}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"backups", "health", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Recovery posture: 0 ok, 1 over target", "over_target", "2h0m0s (target 1h0m0s)", "1m30s"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout misses %q: %s", want, out)
		}
	}
}

func TestRun_ControlPlaneRunbook(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"generated_at": "2026-12-06T10:00:00Z", "markdown": "# Disaster recovery runbook\n"})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"control-plane", "runbook", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
	}
	if gotPath != "/api/v1/control-plane/runbook" || !strings.HasPrefix(stdout.String(), "# Disaster recovery runbook") {
		t.Errorf("path %q stdout %q", gotPath, stdout.String())
	}
}
