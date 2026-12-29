package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupsRestore_PauseApps(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"rsh_1","status":"running","paused_apps":["web","worker"]}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"backups", "restore", "main", "--backup", "bkp_1", "--confirm", "main", "--pause-apps", "--api-url", srv.URL}
	if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != exitOK {
		t.Fatalf("exit = %d, want %d (stderr=%q)", code, exitOK, stderr.String())
	}
	if got["pause_apps"] != true || got["backup_id"] != "bkp_1" {
		t.Errorf("request body = %v", got)
	}
	if !strings.Contains(stderr.String(), "web, worker") {
		t.Errorf("stderr = %q, want the paused app names", stderr.String())
	}
}
