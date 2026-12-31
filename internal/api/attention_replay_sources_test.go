package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/store"
)

func TestExternalBackupAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.externalDBBackups = db
	ctx := context.Background()
	if err := db.UpsertExternalDatabaseBackup(ctx, store.ExternalDatabaseBackup{Name: "crm", TargetID: "t1", Schedule: "0 3 * * *"}); err != nil {
		t.Fatal(err)
	}
	run := func(id, startedAt, status string) {
		t.Helper()
		row := store.ExternalDatabaseBackupRun{ID: id, Name: "crm", TargetID: "t1", StartedAt: startedAt}
		if err := db.StartExternalDatabaseBackupRun(ctx, row); err != nil {
			t.Fatal(err)
		}
		row.Status, row.FinishedAt, row.Error = status, startedAt, "secret driver output"
		if err := db.FinishExternalDatabaseBackupRun(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	run("r1", "2026-12-01T03:00:00Z", store.BackupStatusFailed)
	items := rt.externalBackupAttentionItems(r, []string{AbilityRead}, at("2026-12-01T04:00:00Z"))
	if len(items) != 1 || items[0].Link != "/databases/crm" || strings.Contains(items[0].Detail, "driver output") {
		t.Fatalf("items = %+v, want one failure without driver output", items)
	}

	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-crm", "Deny", AbilityRead, "database:crm", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.externalBackupAttentionItems(hidden, []string{AbilityRead}, at("2026-12-01T04:00:00Z")); len(got) != 0 {
		t.Fatalf("hidden database listed: %+v", got)
	}

	run("r2", "2026-12-02T03:00:00Z", store.BackupStatusSucceeded)
	if got := rt.externalBackupAttentionItems(r, []string{AbilityRead}, at("2026-12-02T04:00:00Z")); len(got) != 0 {
		t.Fatalf("items after success = %+v", got)
	}
	if got := rt.externalBackupAttentionItems(r, []string{AbilityRead}, at("2026-12-05T04:00:00Z")); len(got) != 1 {
		t.Fatalf("missed schedule items = %+v, want one", got)
	}
}

func TestLogArchiveAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.SetStorage(StorageDeps{Archive: db})
	ctx := context.Background()
	target := seedBackupTargetForAPI(t, db)
	if err := db.UpsertLogArchivePolicy(ctx, store.LogArchivePolicy{ID: "p1", TargetID: target.ID, Enabled: true,
		IntervalSeconds: 3600, CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	record := func(runErr string) {
		t.Helper()
		if err := db.RecordLogArchivePolicyRun(ctx, "p1", "2026-12-01T01:00:00Z", 0, runErr); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	r := req.WithContext(context.WithValue(req.Context(), teamScopeKey{}, (*teamScope)(nil)))
	root := []string{AbilityRead, AbilityRoot}

	record("access denied")
	items := rt.logArchiveAttentionItems(r, root)
	if len(items) != 1 || items[0].Subject != "global" || !strings.Contains(items[0].Detail, "access denied") {
		t.Fatalf("items = %+v, want the global policy", items)
	}
	if got := rt.logArchiveAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("global policy shown without root: %+v", got)
	}
	record("")
	if got := rt.logArchiveAttentionItems(r, root); len(got) != 0 {
		t.Fatalf("items after success = %+v", got)
	}
}

func TestStandbyAttentionStates(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]int{
		cpbackup.StandbyFailed: 1, cpbackup.StandbyStale: 1,
		cpbackup.StandbyFresh: 0, cpbackup.StandbyOff: 0, cpbackup.StandbyPending: 0,
	} {
		if got := standbyStatusItems(cpbackup.StandbyStatus{State: state}); len(got) != want {
			t.Errorf("%s: items = %+v, want %d", state, got, want)
		}
	}
}
