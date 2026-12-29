package mcptools

import (
	"io"
	"net/http"
	"slices"
	"testing"
)

func TestVolumeBackupAndVerifyTools(t *testing.T) {
	var calls []string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/backup-targets" {
			_, _ = io.WriteString(w, `[{"id":"bkt_1","name":"main"}]`)
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `[{"id":"bkv_1","status":"passed"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"new_1","status":"running"}`)
	})
	var started databaseBackupOutput
	decodeStructured(t, call(t, session, "create_volume_backup", map[string]any{"name": "web", "volume": "data"}), &started)
	if started.ID != "new_1" {
		t.Fatalf("started = %+v", started)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"verify_backup", map[string]any{"name": "web", "volume": "data", "backup_id": "bkh_1"}},
		{"verify_backup", map[string]any{"name": "main", "backup_id": "bkh_2"}},
		{"list_backup_verifications", map[string]any{"name": "web", "volume": "data", "backup_id": "bkh_1"}},
	} {
		if res := call(t, session, c.tool, c.args); res.IsError {
			t.Fatalf("%s failed: %s", c.tool, toolResultText(res))
		}
	}
	want := []string{
		"POST /api/v1/apps/web/volumes/data/backups",
		"POST /api/v1/apps/web/volumes/data/backups/bkh_1/verify",
		"POST /api/v1/databases/main/backups/bkh_2/verify",
		"GET /api/v1/apps/web/volumes/data/backups/bkh_1/verifications",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestVolumeBackupAndVerifyTools_Surface403(t *testing.T) {
	assertToolsSurface403(t, []toolCase{
		{tool: "create_volume_backup", args: map[string]any{"name": "web", "volume": "data", "target_id": "bkt_1"}},
		{tool: "verify_backup", args: map[string]any{"name": "main", "backup_id": "bkh_1"}},
	})
}
