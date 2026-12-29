package mcptools

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBackupScheduleTools(t *testing.T) {
	var calls []string
	var put string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			put = string(b)
		}
		body := `{"id":"bkp_1","backup_target_id":"t1","backup_retain":7,"backup_schedule":"0 2 * * *","target_id":"t1","schedule":"0 3 * * *"}`
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			body = `{"id":"bkp_1","status":"canceled"}`
		}
		_, _ = io.WriteString(w, body)
	})
	var set backupScheduleOutput
	decodeStructured(t, call(t, session, "set_database_backup_schedule", map[string]any{"name": "main", "schedule": "0 3 * * *"}), &set)
	if !strings.Contains(put, `"retain":7`) || !strings.Contains(put, `"keep_retention":true`) || set.TargetID != "t1" {
		t.Fatalf("put = %s, result = %+v", put, set)
	}
	var canceled cancelBackupRunOutput
	decodeStructured(t, call(t, session, "cancel_backup_run", map[string]any{"id": "bkp_1", "confirm": true}), &canceled)
	if canceled.Status != "canceled" || calls[len(calls)-1] != "POST /api/v1/backups/runs/bkp_1/cancel" {
		t.Fatalf("canceled = %+v, calls = %v", canceled, calls)
	}
	n := len(calls)
	if res := call(t, session, "pause_database_backup", map[string]any{"name": "main", "paused": true}); !res.IsError || len(calls) != n {
		t.Fatalf("pause without confirm: error = %v, calls = %v", res.IsError, calls[n:])
	}
}

func TestBackupScheduleTools_Surface403(t *testing.T) {
	assertToolsSurface403(t, []toolCase{
		{tool: "set_database_backup_schedule", args: map[string]any{"name": "main", "schedule": "0 3 * * *"}},
		{tool: "pause_database_backup", args: map[string]any{"name": "main", "paused": true, "confirm": true}},
		{tool: "cancel_backup_run", args: map[string]any{"id": "bkp_1", "confirm": true}},
	})
}
