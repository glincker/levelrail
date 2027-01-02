package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// noPerRowStore fails the test on every per row read the attention feed used to make.
type noPerRowStore struct {
	*store.DB
	t *testing.T
}

func (s noPerRowStore) ListBackupHistory(context.Context, string, int, *time.Time) ([]store.BackupHistory, error) {
	s.t.Error("per database backup history read")
	return nil, nil
}

func (s noPerRowStore) ListComposeServiceBackupRuns(context.Context, string, string, int) ([]store.ComposeServiceBackupRun, error) {
	s.t.Error("per service compose run read")
	return nil, nil
}

func (s noPerRowStore) ListStatusWebhookDeliveries(context.Context, string, int) ([]store.StatusWebhookDelivery, error) {
	s.t.Error("per webhook delivery read")
	return nil, nil
}

func TestAttentionReadsDoNotGrowWithPausedSchedules(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedComposeApp(t, db)
	target := seedBackupTargetForAPI(t, db)
	if err := db.UpsertComposeServiceBackup(ctx, store.ComposeServiceBackup{App: "shop", Service: "db", Engine: store.EnginePostgres,
		BackupTargetID: target.ID, BackupSchedule: "0 3 * * *", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetComposeServiceBackupPaused(ctx, "shop", "db", true); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDatabaseBackupSchedule(ctx, name, target.ID, "0 3 * * *", 1, 0); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDatabaseBackupPaused(ctx, name, true); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateStatusWebhook(ctx, store.StatusWebhook{ID: name, URL: "https://hooks.example/" + name}, 0); err != nil {
			t.Fatal(err)
		}
		if err := db.SetStatusWebhookPaused(ctx, name, true, statusWebhookAutoPauseReason); err != nil {
			t.Fatal(err)
		}
	}
	r := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/", nil))
	// An ownerless token sees every app and database.
	r.Header.Set("Authorization", "Bearer "+seedMatrixToken(t, db, "attention-reader", []string{AbilityRead}))
	reader := r
	wrapped := noPerRowStore{DB: db, t: t}
	rt.backupHistory, rt.composeDBBackups, rt.statusHooksStore = wrapped, wrapped, wrapped

	items := rt.pausedBackupAttentionItems(reader, []string{AbilityRead}, time.Now())
	if len(items) != 3 {
		t.Errorf("paused backup items = %+v, want 3", items)
	}
	// The compose app "shop" has no service of its own name, only shop-db and shop-web.
	if !slices.ContainsFunc(items, func(it attention.Item) bool {
		return it.ID == attention.KindBackupPaused+":compose:shop/db"
	}) {
		t.Error("paused compose backup is missing")
	}
	if items := rt.statusWebhookAttentionItems(r, []string{AbilityRoot}); len(items) != 2 {
		t.Errorf("webhook items = %+v, want 2", items)
	}
}
