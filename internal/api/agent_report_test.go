package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildAgentReportCountsAndUndone(t *testing.T) {
	call := func(at, method, path string, status int) store.AuditEntry {
		return store.AuditEntry{ActorType: "token", AgentName: "bot", Method: method, Path: path, StatusCode: status, CreatedAt: at}
	}
	// Newest first, as the store lists them.
	rows := buildAgentReport([]store.AuditEntry{
		{ActorType: "session", Method: "POST", Path: "/api/v1/apps/web/deploys/d1/rollback", StatusCode: 202, CreatedAt: "6"},
		call("5", "POST", "/api/v1/apps", 403),
		{ActorType: "system", ActorName: "agent:bot", Action: agentHeldAction, CreatedAt: "4"},
		call("3", "DELETE", "/api/v1/apps/api", 202),
		call("2", "POST", "/api/v1/apps/web/deploys", 202),
		call("1", "GET", "/api/v1/apps", 200),
	})
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	got := rows[0]
	if got.Requests != 4 || got.Changes != 1 || got.Held != 1 || got.Refused != 1 || got.Undone != 1 {
		t.Fatalf("row = %+v", got)
	}
}

func TestRestoreTargetKey(t *testing.T) {
	if got := restoreTargetKey("/api/v1/recently-deleted/database/shop/restore"); got != "database/shop" {
		t.Fatalf("key = %q", got)
	}
	if got := restoreTargetKey("/api/v1/apps/restore"); got != "" {
		t.Fatalf("key = %q", got)
	}
}
