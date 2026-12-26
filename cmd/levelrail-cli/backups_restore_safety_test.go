package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRun_BackupsRestore_SafetyBackup(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(restoreHistoryResource{ID: "rsh_1", Status: "running"})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"backups", "restore", "main", "--backup", "bkp_1", "--confirm", "main", "--safety-backup", "--api-url", srv.URL}
	if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != exitOK {
		t.Fatalf("exit = %d, want %d (stderr=%q)", code, exitOK, stderr.String())
	}
	if got["safety_backup"] != true || got["backup_id"] != "bkp_1" {
		t.Errorf("request body = %v", got)
	}
}
