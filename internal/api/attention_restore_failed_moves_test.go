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

func TestPITRAndNodeMoveFailureAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	ctx := context.Background()
	stamp := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format(time.RFC3339) }

	pitr := func(id, database, status string, ago time.Duration) {
		t.Helper()
		if err := db.StartPITRRestoreHistory(ctx, store.PITRRestoreHistory{ID: id, DatabaseName: database, BaseBackupHistoryID: "b1", TargetTimestamp: stamp(ago), StartedAt: stamp(ago)}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishPITRRestoreHistory(ctx, id, status, "disk full", stamp(ago)); err != nil {
			t.Fatal(err)
		}
	}
	move := func(id, kind, resource, status, drain string, ago time.Duration) {
		t.Helper()
		m := store.NodeMove{ID: id, Kind: kind, Resource: resource, FromNodeID: "a", ToNodeID: "b", DrainID: drain, StartedAt: stamp(ago)}
		if err := db.CreateNodeMove(ctx, m); err != nil {
			t.Fatal(err)
		}
		m.Status, m.Error, m.UpdatedAt, m.FinishedAt = status, "no space", stamp(ago), stamp(ago)
		if err := db.SaveNodeMove(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	seedRestoreDatabases(t, db, "shop", "orders")
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	pitr("p1", "shop", store.BackupStatusFailed, time.Hour)
	pitr("p2", "fixed", store.BackupStatusFailed, 2*time.Hour)
	pitr("p3", "fixed", store.BackupStatusSucceeded, time.Hour)
	// A failure of an earlier database with the same name says nothing about this one.
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "reused", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	pitr("p4", "reused", store.BackupStatusFailed, time.Hour)
	move("m1", store.NodeMoveKindApp, "web", store.NodeMoveStatusFailed, "", time.Hour)
	move("m2", store.NodeMoveKindDatabase, "orders", store.NodeMoveStatusRolledBack, "", time.Hour)
	move("m3", store.NodeMoveKindApp, "drained", store.NodeMoveStatusFailed, "drain1", time.Hour)
	move("m4", store.NodeMoveKindApp, "again", store.NodeMoveStatusFailed, "", 2*time.Hour)
	move("m5", store.NodeMoveKindApp, "again", store.NodeMoveStatusSucceeded, "", time.Hour)

	feed := func(req *http.Request) map[string]attention.Item {
		out := map[string]attention.Item{}
		for _, it := range fetchFeed(t, rt, req) {
			if it.Kind == attention.KindRestoreFailed || it.Kind == attention.KindMoveFailed {
				out[it.Subject] = it
			}
		}
		return out
	}
	get := func() *http.Request { return authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "") }

	got := feed(get())
	if len(got) != 3 {
		t.Fatalf("items = %v, want shop, web and orders", got)
	}
	for subject, want := range map[string]struct{ kind, link string }{
		"shop":   {attention.KindRestoreFailed, "/databases/shop"},
		"web":    {attention.KindMoveFailed, "/apps/web"},
		"orders": {attention.KindMoveFailed, "/databases/orders"},
	} {
		if it := got[subject]; it.Kind != want.kind || it.Link != want.link {
			t.Errorf("%s = %q %q, want %q %q", subject, it.Kind, it.Link, want.kind, want.link)
		}
	}

	scoped := get()
	scoped.Header.Del("Cookie")
	scoped.Header.Set("Authorization", "Bearer "+limitedToken(t, db, []string{AbilityRead}, AbilityRead, "unrelated"))
	doc := `{"Statement":[{"Effect":"Deny","Action":["` + AbilityRead + `"],"Resource":["database:shop","database:orders"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_db", Name: "db", Document: doc}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_db", "pol_db", store.PrincipalTypeToken, "lim"); err != nil {
		t.Fatal(err)
	}
	if seen := feed(scoped); seen["shop"].ID != "" || seen["orders"].ID != "" {
		t.Errorf("token denied the databases sees %v", seen)
	}
}
