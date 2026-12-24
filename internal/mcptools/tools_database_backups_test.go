package mcptools

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDatabaseBackupTools(t *testing.T) {
	var sentTarget string
	session := newOptionsSession(t, Options{Mode: ModeStandard}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/backup-targets":
			_, _ = io.WriteString(w, `[{"id":"bkt_1","name":"main"}]`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/databases/main/backups":
			var body apiclient.TriggerBackupRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentTarget = body.TargetID
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"id":"bkh_2","status":"running"}`)
		default:
			_, _ = io.WriteString(w, `[{"id":"bkh_1","status":"succeeded"}]`)
		}
	}))
	var started apiclient.BackupHistoryResource
	decodeStructured(t, call(t, session, "create_database_backup", map[string]any{"name": "main"}), &started)
	if started.ID != "bkh_2" || sentTarget != "bkt_1" {
		t.Fatalf("started = %+v with target %q, want bkh_2 on the only target", started, sentTarget)
	}
	if res := call(t, session, "list_database_backups", map[string]any{"name": "main"}); res.IsError {
		t.Fatalf("list_database_backups failed: %+v", res.Content)
	}
}
