package api

import (
	"testing"
	"time"
)

func TestGroupAgentSittings(t *testing.T) {
	base := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	row := func(ago time.Duration, method, path string, status int, undo *agentUndoResource) agentActivityEntryResource {
		return agentActivityEntryResource{
			auditLogEntryResource: auditLogEntryResource{CreatedAt: base.Add(-ago).Format(time.RFC3339Nano), Method: method, Path: path, StatusCode: status},
			Undo:                  undo,
		}
	}
	got := groupAgentSittings([]agentActivityEntryResource{
		row(0, "POST", "/api/v1/apps/web/deploys", 202, &agentUndoResource{Kind: "rollback", Path: "/api/v1/apps/web/deploys/dep_1/rollback", TargetID: "dep_1"}),
		row(time.Minute, "POST", "/api/v1/databases/main/query", 200, nil),
		row(2*time.Minute, "GET", "/api/v1/apps", 200, nil),
		row(3*time.Minute, "POST", "/api/v1/apps/web/restart", 403, nil),
		row(2*time.Hour, "DELETE", "/api/v1/databases/old", 204, &agentUndoResource{Kind: "restore", Path: "/api/v1/recently-deleted/database/old/restore"}),
	}, 30*time.Minute)

	if len(got) != 2 || len(got[0].Steps) != 2 || len(got[1].Steps) != 1 {
		t.Fatalf("sittings = %+v", got)
	}
	want := []struct{ reversal, command string }{
		{reversalExact, "apps deploys rollback-to web dep_1"},
		{reversalNone, ""},
		{reversalRestorePoint, "apps recently-deleted restore database old"},
	}
	steps := append(append([]agentSessionStep{}, got[0].Steps...), got[1].Steps...)
	for i, w := range want {
		if steps[i].Reversal != w.reversal || steps[i].Command != w.command {
			t.Errorf("step %d = %+v, want %+v", i, steps[i], w)
		}
	}
}
