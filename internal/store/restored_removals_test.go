package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A database deleted before the backup and created again after it must not be purged by the old row.
func TestClearRestoredRemovals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "restored.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "i:1"}); err != nil {
		t.Fatal(err)
	}
	const at = "2026-01-01T00:00:00Z"
	for _, q := range []string{
		`INSERT INTO pending_teardowns (name, created_at) VALUES ('web', '` + at + `')`,
		`INSERT INTO database_teardown_jobs (name, purge, created_at) VALUES ('orders', 1, '` + at + `')`,
		`INSERT INTO spread_cleanup_nodes (service_name, node_id, added_at) VALUES ('web', 'n1', '` + at + `')`,
		`INSERT INTO recently_deleted (kind, name, snapshot, deleted_at) VALUES ('app', 'shop', '{"Name":"shop","Labels":{"remove-dns-on-expiry":"true","team":"a"}}', '` + at + `')`,
		`INSERT INTO recently_deleted (kind, name, snapshot, deleted_at) VALUES ('app', 'site', '{"Name":"site","undo":{"needs":["git_source"],"remove_dns":true}}', '` + at + `')`,
		`INSERT INTO recently_deleted (kind, name, snapshot, deleted_at) VALUES ('app', 'odd', 'not json', '` + at + `')`,
		`INSERT INTO node_drains (id, node_id, status, started_at, updated_at) VALUES ('d1', 'n1', 'running', '` + at + `', '` + at + `')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := db.SaveSuspendedDesiredService(ctx, DesiredService{Name: "moving", Image: "i:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateNodeMove(ctx, NodeMove{ID: "m2", Kind: "app", Resource: "moving", ToNodeID: "n2", Phase: "copy", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	for q, args := range map[string][]any{
		`INSERT INTO plugins (name, version, kind, publisher, image, digest, manifest, signature, key_id, state, installed_at, installed_by, updated_at) VALUES ('p', '1', 'k', 'x', 'i', 'd', '{}', 's', 'k', 'removing', ?, 'a', ?)`: {at, at},
		`UPDATE tailscale_settings SET cleanup = 1`:                                                nil,
		`INSERT INTO sandboxes (id, name, created_at, expires_at) VALUES ('past', 'past', ?, ?)`:   {now.Unix() - 7200, now.Unix() - 3600},
		`INSERT INTO sandboxes (id, name, created_at, expires_at) VALUES ('later', 'later', ?, ?)`: {now.Unix() - 7200, now.Unix() + 60},
		`INSERT INTO preview_environments (id, app_name, pr_number, preview_app_id, branch, head_sha, status, created_at, updated_at) VALUES ('pr', 'web', 1, 'pr', 'b', 's', 'ready', ?, ?)`: {at, at},
		`INSERT INTO preview_environments (id, app_name, pr_number, preview_app_id, branch, head_sha, status, status_reason, created_at, updated_at) VALUES
			('going', 'web', 2, 'going', 'b', 's', 'removing', 'teardown left 1 resource(s) undeleted: x', ?1, ?1),
			('old', 'web', 3, 'old', 'b', 's', 'failed', 'teardown left 1 resource(s) undeleted: x', ?1, ?1),
			('broken', 'web', 4, 'broken', 'b', 's', 'failed', 'the build failed', ?1, ?1)`: {at},
		`INSERT INTO branch_deploys (id, app_name, branch, slug, deploy_app_id, status, created_at, updated_at) VALUES
			('b1', 'web', 'one', 'one', 'web-one', 'removing', ?1, ?1), ('b2', 'web', 'two', 'two', 'web-two', 'active', ?1, ?1)`: {at},
	} {
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.CreateNodeMove(ctx, NodeMove{ID: "m1", Kind: "database", Resource: "orders", ToNodeID: "n1", Phase: "verify", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	if err := ClearRestoredRemovals(ctx, path, now); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	for q, want := range map[string]int{
		`SELECT COUNT(*) FROM pending_teardowns`:      0,
		`SELECT COUNT(*) FROM database_teardown_jobs`: 0,
		`SELECT COUNT(*) FROM spread_cleanup_nodes`:   0,
		`SELECT COUNT(*) FROM recently_deleted`:       3,
		`SELECT COUNT(*) FROM recently_deleted WHERE snapshot = '{"Name":"site","undo":{"needs":["git_source"]}}'`:    1,
		`SELECT COUNT(*) FROM node_moves WHERE status = 'running'`:                                                    0,
		`SELECT COUNT(*) FROM node_drains WHERE status = 'running'`:                                                   0,
		`SELECT COUNT(*) FROM node_moves WHERE error LIKE 'ended by%'`:                                                2,
		`SELECT COUNT(*) FROM plugins WHERE state = 'disabled'`:                                                       1,
		`SELECT cleanup FROM tailscale_settings`:                                                                      0,
		`SELECT expires_at FROM sandboxes WHERE id = 'past'`:                                                          int(now.Unix()) + 3600,
		`SELECT expires_at FROM sandboxes WHERE id = 'later'`:                                                         int(now.Unix()) + 60,
		`SELECT COUNT(*) FROM preview_environments WHERE updated_at = '` + now.Format(time.RFC3339Nano) + `'`:         4,
		`SELECT COUNT(*) FROM preview_environments WHERE status = 'removing' OR status_reason LIKE 'teardown left %'`: 0,
		`SELECT COUNT(*) FROM preview_environments WHERE status = 'failed'`:                                           3,
		`SELECT COUNT(*) FROM preview_environments WHERE status_reason = 'the build failed'`:                          1,
		`SELECT COUNT(*) FROM branch_deploys WHERE id = 'b1' AND status = 'failed'`:                                   1,
		`SELECT COUNT(*) FROM branch_deploys WHERE id = 'b2' AND status = 'active'`:                                   1,
	} {
		var n int
		if err := raw.QueryRowContext(ctx, q).Scan(&n); err != nil || n != want {
			t.Errorf("%s = %d, %v, want %d", q, n, err, want)
		}
	}
	var snap string
	if err := raw.QueryRowContext(ctx, `SELECT snapshot FROM recently_deleted WHERE name = 'shop'`).Scan(&snap); err != nil {
		t.Fatal(err)
	}
	again, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	moves, err := again.ListRestoreEndedMoves(ctx)
	if err != nil || len(moves) != 1 || moves[0].Name != "moving" || !moves[0].Stopped {
		t.Fatalf("ended moves = %+v, %v, want the stopped app only, its database is gone", moves, err)
	}
	if strings.Contains(snap, "remove-dns") || !strings.Contains(snap, `"team":"a"`) {
		t.Errorf("snapshot = %s, want only the DNS order gone", snap)
	}
}

func TestClearRestoredRemovals_OldBackupAndDamagedFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE other (id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := ClearRestoredRemovals(ctx, path, time.Now()); err != nil {
		t.Fatalf("a backup without the tables: %v", err)
	}
	// A table that cannot be cleared must stop the restore.
	if _, err := db.ExecContext(ctx, `CREATE TABLE node_moves (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := ClearRestoredRemovals(ctx, path, time.Now()); err == nil {
		t.Fatal("no error for a table that could not be cleared")
	}
}

func TestStageRestored(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "backup.db"), filepath.Join(dir, "live.db.restoring")
	db, err := sql.Open("sqlite", "file:"+src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `CREATE TABLE pending_teardowns (name TEXT); INSERT INTO pending_teardowns VALUES ('a')`); err != nil {
		t.Fatal(err)
	}
	// Left by an attempt that was cut off.
	for _, p := range []string{dst, dst + "-wal"} {
		if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := StageRestored(ctx, src, dst, time.Now()); err != nil {
		t.Fatal(err)
	}
	staged, err := sql.Open("sqlite", "file:"+dst)
	if err != nil {
		t.Fatal(err)
	}
	var owed int
	if err := staged.QueryRowContext(ctx, `SELECT COUNT(*) FROM pending_teardowns`).Scan(&owed); err != nil || owed != 0 {
		t.Fatalf("teardowns = %d, %v, want none in the staged copy", owed, err)
	}
	_ = staged.Close()

	if _, err := db.ExecContext(ctx, `CREATE TABLE node_moves (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := StageRestored(ctx, src, dst, time.Now()); err == nil {
		t.Fatal("no error for a backup that could not be cleared")
	}
	if left, _ := filepath.Glob(dst + "*"); len(left) != 0 {
		t.Fatalf("a failed copy left %v", left)
	}
}

func TestNewNameGuard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "guard.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	app := func(ctx context.Context, name string) error {
		return db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "i:1"})
	}
	if err := app(ctx, "known"); err != nil {
		t.Fatal(err)
	}
	db.SetNewNameGuard(func(context.Context, string, NameKind) error { return ErrNameInUseOnServer })
	if err := app(ctx, "known"); err != nil {
		t.Fatalf("saving an app that exists = %v", err)
	}
	saves := map[string]error{
		"app":        app(ctx, "held"),
		"other name": app(WithNameTakeBack(ctx, "else"), "held"),
		"insert":     db.InsertDesiredService(ctx, DesiredService{Name: "held", Image: "i:1"}),
		"suspended":  db.SaveSuspendedDesiredService(ctx, DesiredService{Name: "held", Image: "i:1"}),
		"database":   db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "held", Engine: "postgres", Version: "16"}),
		"create":     db.CreateDesiredDatabase(ctx, DesiredDatabase{Name: "held", Engine: "postgres", Version: "16"}),
	}
	for what, err := range saves {
		if !errors.Is(err, ErrNameTaken) {
			t.Errorf("%s = %v, want ErrNameTaken", what, err)
		}
	}
	if err := app(WithNameTakeBack(ctx, "held"), "held"); err != nil {
		t.Fatalf("take back = %v", err)
	}
}

func TestHeldVolumeIsRefusedForEveryWriter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "volumes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	vol := func(name string) ServiceVolume { return ServiceVolume{Name: name, ContainerPath: "/" + name} }
	app := func(name string, volumes ...ServiceVolume) DesiredService {
		return DesiredService{Name: name, Image: "i:1", Volumes: volumes}
	}
	own, held, fresh := vol("app-shop-data"), vol("app-shop-api-data"), vol("app-shop-cache")
	// Without a guard nothing is asked.
	if err := db.SaveDesiredService(ctx, app("shop", own)); err != nil {
		t.Fatal(err)
	}
	db.SetNewNameGuard(func(_ context.Context, name string, kind NameKind) error {
		if kind == NameKindVolume && (name == held.Name || name == own.Name) {
			return ErrNameInUseOnServer
		}
		return nil
	})

	if err := db.SaveDesiredService(ctx, app("shop", own, fresh)); err != nil {
		t.Fatalf("saving with its own volume = %v", err)
	}
	if err := db.UpdateServiceVolumes(ctx, "shop", []ServiceVolume{own}); err != nil {
		t.Fatalf("updating with its own volume = %v", err)
	}
	for what, err := range map[string]error{
		"save":      db.SaveDesiredService(ctx, app("shop", own, held)),
		"suspended": db.SaveSuspendedDesiredService(ctx, app("shop", own, held)),
		"volumes":   db.UpdateServiceVolumes(ctx, "shop", []ServiceVolume{own, held}),
		"insert":    db.InsertDesiredService(ctx, app("new", held)),
		"other app": db.SaveDesiredService(WithNameTakeBack(ctx, "else"), app("new", held)),
	} {
		var refused *HeldVolumeError
		if !errors.As(err, &refused) || refused.Volume != held.Name || !errors.Is(err, ErrNameInUseOnServer) {
			t.Errorf("%s = %v, want %s refused", what, err, held.Name)
		}
	}
	svc, err := db.GetDesiredService(ctx, "shop")
	if err != nil || len(svc.Volumes) != 1 || svc.Volumes[0].Name != own.Name {
		t.Fatalf("app = %+v, %v, want only its own volume", svc, err)
	}
	// Recorded for this app instance: detached before, so it may come back, but only to this app.
	id, err := db.ServiceInstanceID(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppVolumeInstance(ctx, held.Name, id); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertDesiredService(ctx, app("other", held)); !errors.Is(err, ErrNameInUseOnServer) {
		t.Fatalf("volume of another app = %v, want refused", err)
	}
	if err := db.UpdateServiceVolumes(ctx, "shop", []ServiceVolume{own, held}); err != nil {
		t.Fatalf("attaching its own volume again = %v", err)
	}
	if err := db.InsertDesiredService(WithNameTakeBack(ctx, "new"), app("new", held)); err != nil {
		t.Fatalf("take back = %v", err)
	}
}
