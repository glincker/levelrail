package store

import (
	"context"
	"testing"
	"time"
)

func seedOwnedBackup(t *testing.T, db *DB, h BackupHistory) {
	t.Helper()
	ctx := context.Background()
	if err := db.StartBackupHistory(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, h.ID, BackupStatusSucceeded, 1, "", "", h.StartedAt); err != nil {
		t.Fatal(err)
	}
}

func TestPruneBackupHistory_LeavesEarlierDatabaseOfSameName(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	target := seedBackupTarget(t, db)
	create := func() {
		t.Helper()
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "shop", Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	row := func(id string, hours int) BackupHistory {
		return BackupHistory{ID: id, DatabaseName: "shop", TargetID: target.ID, ObjectKey: id,
			StartedAt: time.Now().Add(time.Duration(hours) * time.Hour).UTC().Format(time.RFC3339)}
	}
	create()
	seedOwnedBackup(t, db, row("old", 1))
	if err := db.DeleteDesiredDatabase(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	create()
	seedOwnedBackup(t, db, row("new1", 2))
	seedOwnedBackup(t, db, row("new2", 3))

	pruned, err := db.PruneBackupHistory(ctx, "shop", 1, time.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 2 {
		t.Fatalf("pruned = %+v, want only the current database's two", pruned)
	}
	if _, err := db.GetBackupHistory(ctx, "old"); err != nil {
		t.Fatalf("earlier database's backup was pruned: %v", err)
	}
}

func TestVolumeRetention_LeavesEarlierAppOfSameName(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	target := seedBackupTarget(t, db)
	create := func() {
		t.Helper()
		if err := db.SaveDesiredService(ctx, DesiredService{Name: "wiki", Image: "wiki:1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ServiceInstanceID(ctx, "wiki"); err != nil {
			t.Fatal(err)
		}
	}
	row := func(id, startedAt string) BackupHistory {
		return BackupHistory{ID: id, ResourceKind: BackupResourceKindVolume, ServiceName: "wiki", VolumeName: "data",
			TargetID: target.ID, ObjectKey: id, StartedAt: startedAt}
	}
	create()
	seedOwnedBackup(t, db, row("old", "2026-08-01T00:00:00Z"))
	if err := db.DeleteDesiredService(ctx, "wiki"); err != nil {
		t.Fatal(err)
	}
	create()
	seedOwnedBackup(t, db, row("new1", "2026-08-02T00:00:00Z"))
	seedOwnedBackup(t, db, row("new2", "2026-08-03T00:00:00Z"))

	listed, err := db.ListSucceededVolumeBackups(ctx, "wiki", "data")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("retention candidates = %+v, want the current app's two", listed)
	}
	pruned, err := db.PruneServiceVolumeBackupHistory(ctx, "wiki", "data", 1, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 1 || pruned[0].ObjectKey != "new1" {
		t.Fatalf("pruned = %+v, want new1 only", pruned)
	}
	if _, err := db.GetBackupHistory(ctx, "old"); err != nil {
		t.Fatalf("earlier app's backup was pruned: %v", err)
	}
}

func TestVolumeRetention_SoftDeletePurgeRecreate(t *testing.T) {
	ctx := context.Background()
	for name, purge := range map[string]func(*DB) error{
		"now":     func(db *DB) error { return db.PurgeDeletedAppData(ctx, "wiki") },
		"expired": func(db *DB) error { _, err := db.PurgeRecentlyDeleted(ctx, time.Now().Add(time.Hour)); return err },
	} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			target := seedBackupTarget(t, db)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			app := DesiredService{Name: "wiki", Image: "wiki:1"}
			member := DesiredService{Name: "shop-db", AppID: "shop", Image: "postgres:16"}
			must(db.SaveApp(ctx, App{ID: "shop", Name: "shop"}))
			must(db.SaveDesiredService(ctx, app))
			must(db.SaveDesiredService(ctx, member))
			seedOwnedBackup(t, db, BackupHistory{ID: "old", ResourceKind: BackupResourceKindVolume, ServiceName: "wiki", VolumeName: "data",
				TargetID: target.ID, ObjectKey: "old", StartedAt: "2026-08-01T00:00:00Z"})
			must(db.StartComposeServiceBackupRun(ctx, ComposeServiceBackupRun{ID: "c-old", App: "shop", Service: "db", TargetID: target.ID, ObjectKey: "c-old", StartedAt: "2026-08-01T00:00:00Z"}))
			must(db.FinishComposeServiceBackupRun(ctx, "c-old", BackupStatusSucceeded, 1, "", "", "2026-08-01T00:00:00Z"))

			must(db.DeleteDesiredService(WithKeptRevisions(ctx), "wiki"))
			must(db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedApp, Name: "wiki", Snapshot: "{}"}))
			must(purge(db))
			must(db.DeleteDesiredService(ctx, "shop-db"))
			must(db.SaveDesiredService(ctx, app))
			must(db.SaveDesiredService(ctx, member))
			seedOwnedBackup(t, db, BackupHistory{ID: "new", ResourceKind: BackupResourceKindVolume, ServiceName: "wiki", VolumeName: "data",
				TargetID: target.ID, ObjectKey: "new", StartedAt: "2026-08-02T00:00:00Z"})

			later := time.Now().Add(24 * time.Hour)
			pruned, err := db.PruneServiceVolumeBackupHistory(ctx, "wiki", "data", 1, later)
			must(err)
			if len(pruned) != 1 || pruned[0].ObjectKey != "new" {
				t.Fatalf("pruned = %+v, want new only", pruned)
			}
			dumps, err := db.PruneComposeServiceBackupRuns(ctx, "shop", "db", 1, later)
			must(err)
			if len(dumps) != 0 {
				t.Fatalf("pruned the earlier app's dumps: %+v", dumps)
			}
			if runs, err := db.ListComposeServiceBackupRuns(ctx, "shop", "db", 10); err != nil || len(runs) != 0 {
				t.Fatalf("newcomer list = %+v, %v", runs, err)
			}
			if runs, err := db.ListComposeServiceBackupRuns(WithLegacyBackups(ctx), "shop", "db", 10); err != nil || len(runs) != 1 {
				t.Fatalf("root list = %+v, %v", runs, err)
			}
		})
	}
}

func TestUndoneDatabaseDeleteKeepsIdentityAndSelector(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	shop := DesiredDatabase{Name: "shop", Engine: EnginePostgres, Version: "16"}
	must(db.CreateDesiredDatabase(ctx, shop))
	must(db.SetPlacementSelector(ctx, "database", "shop", map[string]string{"disk": "ssd"}))
	before, err := db.GetDesiredDatabase(ctx, "shop")
	must(err)
	must(db.DeleteDesiredDatabase(ctx, "shop"))
	must(db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedDatabase, Name: "shop", Snapshot: "{}"}))
	must(db.ParkDatabaseNameSettings(ctx, "shop"))

	must(db.CreateDesiredDatabase(ctx, *before))
	after, err := db.GetDesiredDatabase(ctx, "shop")
	must(err)
	if after.InstanceID != before.InstanceID || after.CreatedAt != before.CreatedAt || after.WALRoot != before.WALRoot {
		t.Fatalf("identity = %q %q %q, want %q %q %q", after.InstanceID, after.CreatedAt, after.WALRoot, before.InstanceID, before.CreatedAt, before.WALRoot)
	}
	entry, err := db.GetRecentlyDeleted(ctx, RecentlyDeletedDatabase, "shop")
	must(err)
	must(db.RestoreDatabaseNameSettings(ctx, "shop", entry.Snapshot))
	sel, err := db.GetPlacementSelector(ctx, "database", "shop")
	must(err)
	if sel["disk"] != "ssd" {
		t.Fatalf("selector after undo = %v", sel)
	}

	must(db.DeleteDesiredDatabase(ctx, "shop"))
	must(db.CreateDesiredDatabase(ctx, shop))
	sel, err = db.GetPlacementSelector(ctx, "database", "shop")
	must(err)
	if len(sel) != 0 {
		t.Fatalf("new database inherited selector %v", sel)
	}
}
