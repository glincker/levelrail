package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestRestoreFailedAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedRestoreBackup(t, db)
	cookie := loginTestSession(t, rt, db)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	ctx := context.Background()
	stamp := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format(time.RFC3339) }
	clone := func(id, source, target, status string, ago time.Duration) {
		t.Helper()
		if err := db.StartCloneRestore(ctx, store.CloneRestore{ID: id, SourceDatabaseName: source, NewDatabaseName: target, BackupHistoryID: "b1", StartedAt: stamp(ago)}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishCloneRestore(ctx, id, status, "disk full", stamp(ago)); err != nil {
			t.Fatal(err)
		}
	}
	seedRestoreDatabases(t, db, "shop-copy", "other-copy", "fixed-copy", "old-copy")
	clone("c1", "shop", "shop-copy", store.BackupStatusFailed, 2*time.Hour)
	clone("c2", "other", "other-copy", store.BackupStatusFailed, 2*time.Hour)
	clone("c3", "fixed", "fixed-copy", store.BackupStatusFailed, 2*time.Hour)
	clone("c4", "fixed", "fixed-copy", store.BackupStatusSucceeded, time.Hour)
	clone("c5", "old", "old-copy", store.BackupStatusFailed, 400*24*time.Hour)

	feed := func(req *http.Request) map[string]attention.Item {
		out := map[string]attention.Item{}
		for _, it := range fetchFeed(t, rt, req) {
			if it.Kind == attention.KindRestoreFailed {
				out[it.Subject] = it
			}
		}
		return out
	}
	get := func() *http.Request { return authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "") }

	got := feed(get())
	if len(got) != 2 || got["shop-copy"].ID == "" || got["other-copy"].ID == "" {
		t.Fatalf("items = %v, want shop-copy and other-copy", got)
	}

	scoped := get()
	scoped.Header.Del("Cookie")
	scoped.Header.Set("Authorization", "Bearer "+limitedToken(t, db, []string{AbilityRead}, AbilityRead, "unrelated"))
	doc := `{"Statement":[{"Effect":"Deny","Action":["` + AbilityRead + `"],"Resource":["database:shop"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_db", Name: "db", Document: doc}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_db", "pol_db", store.PrincipalTypeToken, "lim"); err != nil {
		t.Fatal(err)
	}
	if seen := feed(scoped); len(seen) != 1 || seen["other-copy"].ID == "" {
		t.Errorf("token denied database:shop sees %v, want only other-copy", seen)
	}

	dismiss := authedRequest(t, cookie, http.MethodPost, "/api/v1/attention/dismiss", `{"item_key":"`+got["shop-copy"].ID+`"}`)
	if code := dismissItem(t, rt, dismiss); code != http.StatusNoContent {
		t.Fatalf("dismiss = %d, want 204", code)
	}
	if after := feed(get()); len(after) != 1 || after["other-copy"].ID == "" {
		t.Errorf("after dismissal = %v, want only other-copy", after)
	}
}

// seedRestoreBackup stores the backup every restore row in these tests points at.
func seedRestoreBackup(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	const at = "2026-08-14T00:00:00Z"
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt", Name: "t", Provider: "aws", Region: "us-east-1", Bucket: "b", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "b1", DatabaseName: "main", TargetID: "tgt", ObjectKey: "k", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
}

// seedRestoreDatabases stores databases that predate every restore in the test.
func seedRestoreDatabases(t *testing.T, db *store.DB, names ...string) {
	t.Helper()
	ctx := context.Background()
	for _, name := range names {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: "postgres", Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE desired_databases SET created_at = '2000-01-01T00:00:00.000Z' WHERE name = ?`, name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRestoreFailedAttentionSubjects(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedRestoreBackup(t, db)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	now := time.Now().UTC()
	clone := func(id, target, status string, ago time.Duration) {
		t.Helper()
		at := now.Add(-ago).Format(time.RFC3339)
		if err := db.StartCloneRestore(ctx, store.CloneRestore{ID: id, SourceDatabaseName: "a", NewDatabaseName: target, BackupHistoryID: "b1", StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishCloneRestore(ctx, id, status, "disk full", at); err != nil {
			t.Fatal(err)
		}
	}
	seedRestoreDatabases(t, db, "b", "c")
	clone("c1", "b", store.BackupStatusFailed, 2*time.Hour)
	clone("c2", "c", store.BackupStatusSucceeded, time.Hour)

	subjects := func() []string {
		var out []string
		for _, it := range fetchFeed(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")) {
			if it.Kind == attention.KindRestoreFailed {
				out = append(out, it.Subject)
			}
		}
		return out
	}
	if got := subjects(); len(got) != 1 || got[0] != "b" {
		t.Fatalf("after a restore as c = %v, want the failure for b", got)
	}
	if err := db.DeleteDesiredDatabase(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if got := subjects(); len(got) != 0 {
		t.Errorf("after deleting b = %v, want none", got)
	}
}

func TestRestoreSubjectStored(t *testing.T) {
	t.Parallel()
	only := func(want string) func(string) bool { return func(n string) bool { return n == want } }
	app, database := only("web"), only("shop")
	for _, tc := range []struct {
		name string
		o    store.RestoreOutcome
		want bool
	}{
		{"database kept", store.RestoreOutcome{Op: store.RestoreOpDatabase, Resource: "shop"}, true},
		{"database deleted", store.RestoreOutcome{Op: store.RestoreOpDatabaseMove, Resource: "gone"}, false},
		{"clone target kept", store.RestoreOutcome{Op: store.RestoreOpClone, Resource: "gone", Target: "shop"}, true},
		{"clone target deleted", store.RestoreOutcome{Op: store.RestoreOpClone, Resource: "shop", Target: "gone"}, false},
		{"app kept", store.RestoreOutcome{Op: store.RestoreOpComposeDB, Resource: "web"}, true},
		{"app deleted", store.RestoreOutcome{Op: store.RestoreOpAppMove, Resource: "gone"}, false},
	} {
		if got := restoreSubjectStored(tc.o, app, database); got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRestoreFailedSkipsRunsOfRecreatedDatabase(t *testing.T) {
	t.Parallel()
	_, db := newTestRouter(t)
	seedRestoreBackup(t, db)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if err := db.StartRestoreHistory(ctx, store.RestoreHistory{ID: "r1", DatabaseName: "orders", BackupHistoryID: "b1", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartCloneRestore(ctx, store.CloneRestore{ID: "c1", SourceDatabaseName: "shop", NewDatabaseName: "copy", BackupHistoryID: "b1", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishCloneRestore(ctx, "c1", store.BackupStatusFailed, "disk full", at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE restore_history SET status = ?, finished_at = ?`, store.BackupStatusFailed, at); err != nil {
		t.Fatal(err)
	}
	// Both names are stored now, but newer than the runs.
	for _, name := range []string{"orders", "copy"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: "postgres", Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.ListRestoreOutcomes(ctx)
	if err != nil || len(rows) != 0 {
		t.Errorf("outcomes = %+v, %v, want none", rows, err)
	}
}

func TestRestoreFailedCloneLinkWithoutSource(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedRestoreBackup(t, db)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	seedRestoreDatabases(t, db, "kept", "gone-copy", "kept-copy")
	for target, source := range map[string]string{"gone-copy": "gone", "kept-copy": "kept"} {
		if err := db.StartCloneRestore(ctx, store.CloneRestore{ID: target, SourceDatabaseName: source, NewDatabaseName: target, BackupHistoryID: "b1", StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishCloneRestore(ctx, target, store.BackupStatusFailed, "disk full", at); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{}
	for _, it := range fetchFeed(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")) {
		if it.Kind == attention.KindRestoreFailed {
			links[it.Subject] = it.Link
		}
	}
	if links["gone-copy"] != "/databases/gone-copy" || links["kept-copy"] != "/databases/kept" {
		t.Errorf("links = %v", links)
	}
}
