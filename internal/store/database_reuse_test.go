package store

import (
	"context"
	"testing"
	"time"
)

func seedDatabaseNameRows(t *testing.T, db *DB) {
	t.Helper()
	const name = "db1"
	ctx := context.Background()
	if err := db.CreateDesiredDatabase(ctx, DesiredDatabase{Name: name, Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDatabaseAccessSettings(ctx, DatabaseAccessSettings{Database: name, Scope: DatabaseNetworkScopePlatform, RequireTLS: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseTLSMode(ctx, name, "on"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordDatabaseAccessUser(ctx, DatabaseAccessUser{ID: "u-" + name, Database: name, Role: "reader", Kind: "user", Preset: "read", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.ClaimDatabaseDataImport(ctx, name, "old.example", 5432, "app", time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseDrillSchedule(ctx, name, 24, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDBUpgradePolicy(ctx, DBUpgradePolicy{DatabaseName: name, AutoUpgrade: "patch", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabasePasswordRotationInterval(ctx, name, 30, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// An entry parked before a table joined databaseNameTables must not lose that table's rows on undo.
func TestDatabaseUndoOfOlderEntryKeepsLaterTables(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedDatabaseNameRows(t, db)
	if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
		t.Fatal(err)
	}
	old := `{"name_settings":{"database_access_settings":[],"database_access_users":[],"database_tls_settings":[],"database_data_imports":[]}}`
	if err := db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedDatabase, Name: "db1", Snapshot: old}); err != nil {
		t.Fatal(err)
	}
	if _, err := insertDesiredDatabase(ctx, db, DesiredDatabase{Name: "db1", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	e, err := db.GetRecentlyDeleted(ctx, RecentlyDeletedDatabase, "db1")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RestoreDatabaseNameSettings(ctx, "db1", e.Snapshot); err != nil {
		t.Fatal(err)
	}
	// The three later tables come back; the four the entry recorded as empty stay empty.
	if got := databaseNameRows(t, db); got != 3 {
		t.Fatalf("rows after undo = %d, want 3", got)
	}
}

func databaseNameRows(t *testing.T, db *DB) int {
	t.Helper()
	const name = "db1"
	total := 0
	for _, table := range databaseNameTables {
		var n int
		//nolint:gosec // table is a package constant
		if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table+` WHERE database_name = ?`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		total += n
	}
	return total
}

func TestDatabaseReuseForgetsOldSettings(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	next := DesiredDatabase{Name: "db1", Engine: EnginePostgres, Version: "16"}
	for _, create := range []func(context.Context, DesiredDatabase) error{db.CreateDesiredDatabase, db.SaveDesiredDatabase} {
		seedDatabaseNameRows(t, db)
		// Saving the live database keeps its own rows.
		if err := db.SaveDesiredDatabase(ctx, next); err != nil {
			t.Fatal(err)
		}
		if got := databaseNameRows(t, db); got != len(databaseNameTables) {
			t.Fatalf("rows after saving a live database = %d, want %d", got, len(databaseNameTables))
		}
		if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
			t.Fatal(err)
		}
		if err := create(ctx, next); err != nil {
			t.Fatal(err)
		}
		if got := databaseNameRows(t, db); got != 0 {
			t.Fatalf("rows inherited by the new database = %d, want 0", got)
		}
		if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDatabaseReuseByUndoKeepsSettings(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedDatabaseNameRows(t, db)
	if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
		t.Fatal(err)
	}
	if err := db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedDatabase, Name: "db1", Snapshot: "{}"}); err != nil {
		t.Fatal(err)
	}
	// An undo of an entry with nothing parked inserts, then restores from the re-read entry.
	if _, err := insertDesiredDatabase(ctx, db, DesiredDatabase{Name: "db1", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	e, err := db.GetRecentlyDeleted(ctx, RecentlyDeletedDatabase, "db1")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RestoreDatabaseNameSettings(ctx, "db1", e.Snapshot); err != nil {
		t.Fatal(err)
	}
	if got := databaseNameRows(t, db); got != len(databaseNameTables) {
		t.Fatalf("rows after undo = %d, want %d", got, len(databaseNameTables))
	}
}

func TestDatabaseParkedSettingsStayWithTheirDatabase(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedDatabaseNameRows(t, db)
	if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
		t.Fatal(err)
	}
	if err := db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedDatabase, Name: "db1", Snapshot: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := db.ParkDatabaseNameSettings(ctx, "db1"); err != nil {
		t.Fatal(err)
	}
	next := DesiredDatabase{Name: "db1", Engine: EnginePostgres, Version: "16"}
	if err := db.CreateDesiredDatabase(ctx, next); err != nil {
		t.Fatal(err)
	}
	if got := databaseNameRows(t, db); got != 0 {
		t.Fatalf("rows inherited by the new database = %d, want 0", got)
	}
	if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
		t.Fatal(err)
	}
	e, err := db.GetRecentlyDeleted(ctx, RecentlyDeletedDatabase, "db1")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RestoreDatabaseNameSettings(ctx, "db1", e.Snapshot); err != nil {
		t.Fatal(err)
	}
	if got := databaseNameRows(t, db); got != len(databaseNameTables) {
		t.Fatalf("rows after undo = %d, want %d", got, len(databaseNameTables))
	}
	mode, err := db.GetDatabaseTLSMode(ctx, "db1")
	if err != nil || mode != DatabaseTLSModeOn {
		t.Fatalf("tls mode after undo = %q, %v", mode, err)
	}
}

func TestDatabaseReuseWhileUndoEntryHoldsName(t *testing.T) {
	for _, parkFirst := range []bool{true, false} {
		db := openTestDB(t)
		ctx := context.Background()
		next := DesiredDatabase{Name: "db1", Engine: EnginePostgres, Version: "16"}
		seedDatabaseNameRows(t, db)
		if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
			t.Fatal(err)
		}
		if err := db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedDatabase, Name: "db1", Snapshot: "{}"}); err != nil {
			t.Fatal(err)
		}
		if parkFirst {
			// A later database gets its own settings, then is purged, which leaves them behind.
			if err := db.ParkDatabaseNameSettings(ctx, "db1"); err != nil {
				t.Fatal(err)
			}
			if err := db.CreateDesiredDatabase(ctx, next); err != nil {
				t.Fatal(err)
			}
			if err := db.SetDatabaseTLSMode(ctx, "db1", "on"); err != nil {
				t.Fatal(err)
			}
			if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.CreateDesiredDatabase(ctx, next); err != nil {
			t.Fatal(err)
		}
		if got := databaseNameRows(t, db); got != 0 {
			t.Fatalf("parkFirst=%v: rows inherited = %d, want 0", parkFirst, got)
		}
		if err := db.DeleteDesiredDatabase(ctx, "db1"); err != nil {
			t.Fatal(err)
		}
		e, err := db.GetRecentlyDeleted(ctx, RecentlyDeletedDatabase, "db1")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.RestoreDatabaseNameSettings(ctx, "db1", e.Snapshot); err != nil {
			t.Fatal(err)
		}
		if got := databaseNameRows(t, db); got != len(databaseNameTables) {
			t.Fatalf("parkFirst=%v: rows after undo = %d, want %d", parkFirst, got, len(databaseNameTables))
		}
	}
}

func TestSetExistingVolumeKeepsSettledQuestion(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.CreateDesiredDatabase(ctx, DesiredDatabase{Name: "db1", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseVolumeResolved(ctx, "db1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseExistingVolume(ctx, "db1", "discard"); err != nil {
		t.Fatal(err)
	}
	d, err := db.GetDesiredDatabase(ctx, "db1")
	if err != nil || !d.VolumeResolved {
		t.Fatalf("database = %+v, %v, want the volume question to stay settled", d, err)
	}
}
