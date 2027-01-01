package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agentundo"
	"github.com/glincker/levelrail/internal/store"
)

func TestOrderSittingInputs(t *testing.T) {
	base := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	res := undoStepResource("/api/v1/apps/web/deploys")
	steps := []agentundo.Step{{At: base, Resource: res, Op: agentundo.OpDeploy}}
	attempts := []store.DeployAttempt{{StartedAt: base.Add(time.Minute)}, {StartedAt: base}, {StartedAt: base.Add(-time.Hour)}}
	if got := unmatchedDeploys(res, steps, attempts, base); len(got) != 1 || !got[0].At.Equal(base.Add(time.Minute)) {
		t.Fatalf("unmatched = %+v", got)
	}
	entry := func(id, method, path string, status int) store.AuditEntry {
		return store.AuditEntry{ID: id, Method: method, Path: path, StatusCode: status, CreatedAt: store.FormatAuditTime(base)}
	}
	got := laterChanges([]store.AuditEntry{
		entry("own", "POST", "/api/v1/apps/web/deploys", 202),
		entry("a", "PUT", "/api/v1/apps/web/env", 200),
		entry("b", "POST", "/api/v1/auth/login", 200),
		entry("c", "POST", "/api/v1/apps/web/restart", 403),
		entry("d", "POST", "/api/v1/apps/bulk", 200),
	}, map[string]bool{"own": true})
	if len(got) != 2 || got[0].Resource != res || got[1].Resource != (agentundo.Resource{}) {
		t.Fatalf("later = %+v", got)
	}
}

func TestLaterChangesCountsSystemChanges(t *testing.T) {
	got := laterChanges([]store.AuditEntry{
		{ID: "a", Method: auditMethodEvent, Path: "/api/v1/resource-advisor/apps/web/auto-apply", StatusCode: 200},
		{ID: "b", Path: "/api/v1/databases/main/params", StatusCode: 200},
		{ID: "c", Method: auditMethodEvent, Path: "/api/v1/auth/device", StatusCode: 200},
	}, nil)
	if len(got) != 2 || got[0].Resource != (agentundo.Resource{Kind: "app", Name: "web"}) || got[1].Resource != (agentundo.Resource{Kind: "database", Name: "main"}) {
		t.Fatalf("later = %+v", got)
	}
}

func TestFamilyChangesCountMemberAgainstParent(t *testing.T) {
	parents := serviceParents([]store.DesiredService{{Name: "shop-api", AppID: "shop"}, {Name: "solo", AppID: "solo"}})
	at := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	for _, pair := range [][2]string{{"shop", "shop-api"}, {"shop-api", "shop"}} {
		step := agentundo.Step{At: at, Resource: agentundo.Resource{Kind: "app", Name: pair[0]}, Op: agentundo.OpDeploy, Reversal: reversalExact}
		later := []agentundo.Change{{At: at.Add(time.Minute), Resource: agentundo.Resource{Kind: "app", Name: pair[1]}}}
		plan := agentundo.Plan(agentundo.Input{Steps: []agentundo.Step{step}, Later: familyChanges(later, []agentundo.Step{step}, parents), LaterComplete: true})
		if len(plan.Blocked) != 1 || plan.Blocked[0].Reason != agentundo.ReasonLaterChange {
			t.Errorf("%v: plan = %+v", pair, plan)
		}
	}
}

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
