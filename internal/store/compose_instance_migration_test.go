package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMigration4538_ReleasesOnlyInstancesPastTheirUndoWindow(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(4537))
	if err != nil {
		t.Fatalf("open at 4537: %v", err)
	}
	for _, q := range []string{
		`PRAGMA foreign_keys = OFF`,
		`INSERT INTO desired_services (name, image, port, updated_at) VALUES ('live', 'i:1', 80, '2026-12-01T00:00:00.000Z')`,
		`INSERT INTO recently_deleted (kind, name, snapshot, last_backup, deleted_by, deleted_at) VALUES ('app', 'undoable', '{}', '', '', '2026-12-01T00:00:00Z')`,
		`INSERT INTO service_instances (name, instance_id) VALUES ('live', 'i-live'), ('undoable', 'i-undo'), ('purged', 'i-gone')`,
		`INSERT INTO backup_history (id, database_name, resource_kind, service_name, volume_name, target_id, object_key, status, started_at, finished_at, instance_id) VALUES
			('live', '', 'volume', 'live', 'data', 't', 'k1', 'succeeded', '', '', 'i-live'),
			('undoable', '', 'volume', 'undoable', 'data', 't', 'k2', 'succeeded', '', '', 'i-undo'),
			('purged', '', 'volume', 'purged', 'data', 't', 'k3', 'succeeded', '', '', 'i-gone')`,
	} {
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = db.Close() }()
	for name, want := range map[string]string{"live": "i-live", "undoable": "i-undo", "purged": ""} {
		h, err := db.GetBackupHistory(ctx, name)
		if err != nil || h.InstanceID != want {
			t.Errorf("%s backup instance = %q, %v, want %q", name, h.InstanceID, err, want)
		}
		var kept int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_instances WHERE name = ?`, name).Scan(&kept); err != nil || (kept == 1) != (want != "") {
			t.Errorf("%s instance rows = %d, %v", name, kept, err)
		}
	}
}

func TestDeleteAppReleasesServiceInstances(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	seedComposeMember(t, db, "shop", "db")
	if err := db.StartComposeServiceBackupRun(ctx, ComposeServiceBackupRun{ID: "old", App: "shop", Service: "db", StartedAt: "2026-08-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteApp(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if runs, err := db.ListComposeServiceBackupRuns(ctx, "shop", "db", 10); err != nil || len(runs) != 0 {
		t.Fatalf("list without a member = %+v, %v", runs, err)
	}
	seedComposeMember(t, db, "shop", "db")
	if _, err := db.ServiceInstanceID(ctx, "shop-db"); err != nil {
		t.Fatal(err)
	}
	if runs, err := db.ListComposeServiceBackupRuns(ctx, "shop", "db", 10); err != nil || len(runs) != 0 {
		t.Fatalf("newcomer list = %+v, %v", runs, err)
	}
	if runs, err := db.ListComposeServiceBackupRuns(WithLegacyBackups(ctx), "shop", "db", 10); err != nil || len(runs) != 1 {
		t.Fatalf("root list = %+v, %v", runs, err)
	}
}
