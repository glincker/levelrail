package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRun_AppVolumeBackupsTrigger_IncludeExcluded(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(backupHistoryResource{ID: "bkh_1", Status: "running"})
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"app-volume-backups", "trigger", "web", "data", "--target", "tgt_1", "--include-excluded", "--api-url", srv.URL})

	if body["include_excluded"] != true || body["target_id"] != "tgt_1" {
		t.Errorf("body = %v, want target_id and include_excluded", body)
	}
}
