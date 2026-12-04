package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestIncidentChangeTimeline_Scoping(t *testing.T) {
	rt, db, adb := newTestRouterWithAlerting(t)
	rt.alertNoise = adb
	rt.SetIncidents(db, 64)
	seedInternalIncident(t, db, "intid1")
	ctx := context.Background()
	before := time.Now().UTC().Add(-90 * time.Minute)
	for _, app := range []string{"web", "other"} {
		seedApp(t, db, app)
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep-" + app, ServiceName: app, Image: "img:v2", Source: "api", Status: "succeeded", StartedAt: before}); err != nil {
			t.Fatal(err)
		}
		if err := db.AddAppEvent(ctx, store.AppEvent{AppName: app, Kind: store.AppEventRestart, Title: "restart " + app, CreatedAt: before.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if err := adb.RecordHistory(ctx, alerting.HistoryEntry{RuleID: "r" + app, RuleName: "5xx " + app, App: app, Event: alerting.EventFired, Outcome: alerting.OutcomeSent, At: before.Add(40 * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := adb.RecordHistory(ctx, alerting.HistoryEntry{RuleID: "rp", RuleName: "database other-db down", Event: alerting.EventFired, Outcome: alerting.OutcomeSent, At: before}); err != nil {
		t.Fatal(err)
	}
	// An audited write inside the window.
	root := seedMatrixToken(t, db, "root1", []string{AbilityRoot})
	if rec := incTokenPost(rt, root, "/api/v1/incidents/intid1/notes", `{"body":"checking"}`); rec.Code >= http.StatusBadRequest {
		t.Fatalf("note = %d %s", rec.Code, rec.Body)
	}
	const path = "/api/v1/incidents/intid1/timeline"
	get := func(plain string) (incidentChangeTimeline, string) {
		t.Helper()
		rec := incTokenGet(rt, plain, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("timeline = %d %s", rec.Code, rec.Body)
		}
		var out incidentChangeTimeline
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out, rec.Body.String()
	}

	full, body := get(root)
	if !full.AuditIncluded || full.Truncated || full.Label != incidentChangeLabel {
		t.Errorf("root flags = %+v", full)
	}
	for _, want := range []string{"dep-web", "dep-other", "restart other", "5xx other", "other-db", "/api/v1/incidents/intid1/notes", phaseBeforeImpact, phaseDuringIncident} {
		if !strings.Contains(body, want) {
			t.Errorf("root timeline lacks %q: %s", want, body)
		}
	}

	scoped := seedMatrixToken(t, db, "ws", []string{AbilityRead, AbilityReadSensitive})
	doc := `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["app:other"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny", Document: doc}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_deny", "pol_deny", store.PrincipalTypeToken, "ws"); err != nil {
		t.Fatal(err)
	}
	limited, body := get(scoped)
	if limited.AuditIncluded {
		t.Error("a non-root caller got audit entries")
	}
	for _, leak := range []string{"other", "/api/v1/", `"audit"`} {
		if strings.Contains(strings.ReplaceAll(body, `"audit_included"`, ""), leak) {
			t.Errorf("limited timeline leaks %q: %s", leak, body)
		}
	}
	if len(limited.Entries) != 3 {
		t.Errorf("limited entries = %d, want deploy, restart and alert of web: %s", len(limited.Entries), body)
	}

	sensitiveOnly := seedMatrixToken(t, db, "sens1", []string{AbilityReadSensitive})
	if none, body := get(sensitiveOnly); len(none.Entries) != 0 || none.Truncated {
		t.Errorf("a caller without read got entries: %s", body)
	}
	viewer := seedMatrixToken(t, db, "viewer1", []string{AbilityRead})
	if rec := incTokenGet(rt, viewer, path); rec.Code != http.StatusForbidden {
		t.Errorf("viewer = %d, want 403", rec.Code)
	}
}

func TestIncidentChangeTimeline_Truncates(t *testing.T) {
	t.Setenv("APP_INCIDENT_TIMELINE_MAX_ROWS", "5")
	rt, db := newTestRouter(t)
	rt.SetIncidents(db, 64)
	seedInternalIncident(t, db, "intid1")
	seedApp(t, db, "web")
	for i := range 7 {
		at := time.Now().UTC().Add(-80*time.Minute + time.Duration(i)*time.Minute)
		if err := db.AddAppEvent(context.Background(), store.AppEvent{AppName: "web", Kind: store.AppEventRestart, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	rec := incTokenGet(rt, seedMatrixToken(t, db, "root1", []string{AbilityRoot}), "/api/v1/incidents/intid1/timeline")
	var out incidentChangeTimeline
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	if !out.Truncated || len(out.Entries) != 5 || len(out.TruncatedSources) != 1 || out.TruncatedSources[0] != changeKindRestart {
		t.Errorf("timeline = %+v", out)
	}
}
