package store

import (
	"strings"
	"testing"
	"time"
)

func TestProxyRepoDeleteIsAllOrNothingAndIDsWin(t *testing.T) {
	db := openTestDB(t)
	ctx, now := t.Context(), time.Now()
	id := strings.Repeat("a1", 16)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// The older row is named like the id of the newer one.
	must(db.InsertProxyRepo(ctx, ProxyRepo{ID: "0old", Name: id, CreatedAt: now, UpdatedAt: now}))
	must(db.InsertProxyRepo(ctx, ProxyRepo{ID: id, Name: "edge", CreatedAt: now, UpdatedAt: now}))
	must(db.InsertProxyRelease(ctx, ProxyRelease{ID: "r1", RepoID: id, CreatedAt: now}))
	if r, ok, err := db.GetProxyRepo(ctx, id); err != nil || !ok || r.Name != "edge" {
		t.Fatalf("lookup by id = %q %v %v", r.Name, ok, err)
	}

	_, err := db.ExecContext(ctx, "CREATE TRIGGER keep_repo BEFORE DELETE ON proxy_repos BEGIN SELECT RAISE(ABORT, 'kept'); END")
	must(err)
	if err := db.DeleteProxyRepo(ctx, id); err == nil {
		t.Fatal("the blocked delete reported success")
	}
	if _, ok, err := db.LatestProxyRelease(ctx, id); !ok || err != nil {
		t.Fatalf("a failed delete removed the history: %v %v", ok, err)
	}
	_, err = db.ExecContext(ctx, "DROP TRIGGER keep_repo")
	must(err)
	must(db.DeleteProxyRepo(ctx, id))
	_, release, _ := db.LatestProxyRelease(ctx, id)
	if other, ok, _ := db.GetProxyRepo(ctx, id); release || !ok || other.ID != "0old" {
		t.Fatalf("after delete: release %v, other row %v %q", release, ok, other.ID)
	}
}
