package store

import (
	"context"
	"errors"
	"testing"
)

func TestBackupTargetMove(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"old", "new"} {
		if err := db.SaveBackupTarget(ctx, BackupTarget{ID: id, Name: id, Provider: BackupProviderAWS, Bucket: id, CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"plain", "based", "tied"} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: name, Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDatabaseBackupSchedule(ctx, name, "old", "0 3 * * *", 7, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE desired_databases SET pitr_enabled = 1 WHERE name IN ('based', 'tied')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE desired_databases SET base_backup_schedule = '0 1 * * 0' WHERE name = 'based'`); err != nil {
		t.Fatal(err)
	}

	plan, err := db.PlanBackupTargetMove(ctx, "old", "new")
	if err != nil || len(plan.Databases) != 2 {
		t.Fatalf("plan = %+v %v", plan, err)
	}
	if _, err := db.MoveBackupTarget(ctx, "old", "new", "wrong"); !errors.Is(err, ErrBackupTargetMoveStale) {
		t.Fatalf("stale = %v", err)
	}
	if _, err := db.MoveBackupTarget(ctx, "old", "new", plan.Hash("old", "new")); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][2]string{"plain": {"new", ""}, "based": {"new", "old"}, "tied": {"old", ""}} {
		d, err := db.GetDesiredDatabase(ctx, name)
		if err != nil || d.BackupTargetID != want[0] || d.BaseBackupTargetID != want[1] {
			t.Errorf("%s = %q/%q %v, want %v", name, d.BackupTargetID, d.BaseBackupTargetID, err, want)
		}
	}
}
