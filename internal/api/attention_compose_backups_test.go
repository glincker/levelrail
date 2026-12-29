package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestComposeBackupAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedComposeApp(t, db)
	target := seedBackupTargetForAPI(t, db)
	if err := db.UpsertComposeServiceBackup(ctx, store.ComposeServiceBackup{App: "shop", Service: "db", Engine: store.EnginePostgres,
		BackupTargetID: target.ID, BackupSchedule: "0 3 * * *", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	run := func(id, startedAt, status string) {
		t.Helper()
		if err := db.StartComposeServiceBackupRun(ctx, store.ComposeServiceBackupRun{ID: id, App: "shop", Service: "db",
			TargetID: target.ID, ObjectKey: "k/" + id, StartedAt: startedAt}); err != nil {
			t.Fatal(err)
		}
		if status == store.BackupStatusRunning {
			return
		}
		if err := db.FinishComposeServiceBackupRun(ctx, id, status, 0, "", "pg_dump: secret driver output", startedAt); err != nil {
			t.Fatal(err)
		}
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	run("csr_1", "2026-12-01T03:00:00Z", store.BackupStatusFailed)
	run("csr_2", "2026-12-02T03:00:00Z", store.BackupStatusRunning)
	items := rt.composeBackupAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "shop/db" || items[0].Link != "/apps/shop/volumes" {
		t.Fatalf("items = %+v, want one for shop/db", items)
	}
	if strings.Contains(items[0].Detail, "driver output") {
		t.Fatalf("driver output leaked: %q", items[0].Detail)
	}

	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-shop", "Deny", AbilityRead, "app:shop", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.composeBackupAttentionItems(hidden, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("hidden app listed: %+v", got)
	}

	run("csr_3", "2026-12-03T03:00:00Z", store.BackupStatusSucceeded)
	if got := rt.composeBackupAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("items after success = %+v", got)
	}
}
