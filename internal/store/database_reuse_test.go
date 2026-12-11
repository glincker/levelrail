package store

import (
	"context"
	"testing"
)

func TestReusedDatabaseName_StartsClean(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	create := func() *DesiredDatabase {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatalf("SaveDesiredDatabase() error = %v", err)
		}
		d, err := db.GetDesiredDatabase(ctx, "main")
		if err != nil {
			t.Fatalf("GetDesiredDatabase() error = %v", err)
		}
		return d
	}
	first := create()
	if err := db.StartBaseBackupHistory(ctx, BaseBackupHistory{ID: "bbh_old", DatabaseName: "main", TargetID: target.ID, StartedAt: "2020-01-01T00:00:00Z"}); err != nil {
		t.Fatalf("StartBaseBackupHistory() error = %v", err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "main"); err != nil {
		t.Fatalf("DeleteDesiredDatabase() error = %v", err)
	}
	second := create()

	if first.WALKeyRoot() == second.WALKeyRoot() || second.WALKeyRoot() == "main" {
		t.Fatalf("wal roots = %q and %q, want a distinct one per instance", first.WALKeyRoot(), second.WALKeyRoot())
	}
	got, err := db.ListBaseBackupHistory(ctx, "main")
	if err != nil || len(got) != 0 {
		t.Fatalf("ListBaseBackupHistory() = %+v, %v, want nothing from the deleted database", got, err)
	}
}
