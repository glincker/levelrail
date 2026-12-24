package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMajorUpgradeLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	u := MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: "2026-10-05T00:00:00Z"}
	if err := db.StartMajorUpgrade(ctx, u); err != nil {
		t.Fatalf("StartMajorUpgrade() error = %v", err)
	}
	if running, err := db.ListRunningMajorUpgrades(ctx); err != nil || len(running) != 1 {
		t.Fatalf("ListRunningMajorUpgrades() = %v, %v, want one", running, err)
	}
	if err := db.UpdateMajorUpgradePhase(ctx, "mu_1", "snapshot", "db-main-data-pre16-mu1"); err != nil {
		t.Fatalf("UpdateMajorUpgradePhase() error = %v", err)
	}
	if err := db.UpdateMajorUpgradePhase(ctx, "mu_1", "restore", ""); err != nil {
		t.Fatalf("UpdateMajorUpgradePhase() keep snapshot error = %v", err)
	}
	got, err := db.GetMajorUpgrade(ctx, "mu_1")
	if err != nil {
		t.Fatalf("GetMajorUpgrade() error = %v", err)
	}
	if got.Phase != "restore" || got.SnapshotVolume != "db-main-data-pre16-mu1" || got.Status != BackupStatusRunning {
		t.Errorf("got %+v, want phase restore, snapshot kept, status running", got)
	}

	snaps, err := db.ListMajorUpgradeSnapshots(ctx)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("ListMajorUpgradeSnapshots() = %v, %v, want one", snaps, err)
	}

	if err := db.FinishMajorUpgrade(ctx, "mu_1", BackupStatusSucceeded, "", "2026-10-05T00:05:00Z"); err != nil {
		t.Fatalf("FinishMajorUpgrade() error = %v", err)
	}
	if err := db.ClearMajorUpgradeSnapshot(ctx, "mu_1"); err != nil {
		t.Fatalf("ClearMajorUpgradeSnapshot() error = %v", err)
	}
	if snaps, _ := db.ListMajorUpgradeSnapshots(ctx); len(snaps) != 0 {
		t.Errorf("snapshots after clear = %v, want none", snaps)
	}
	list, err := db.ListMajorUpgrades(ctx, "main")
	if err != nil || len(list) != 1 || list[0].Status != BackupStatusSucceeded {
		t.Errorf("ListMajorUpgrades() = %+v, %v", list, err)
	}

	if _, err := db.GetMajorUpgrade(ctx, "missing"); !errors.Is(err, ErrMajorUpgradeNotFound) {
		t.Errorf("GetMajorUpgrade(missing) error = %v, want ErrMajorUpgradeNotFound", err)
	}
	if err := db.FinishMajorUpgrade(ctx, "missing", BackupStatusFailed, "", ""); !errors.Is(err, ErrMajorUpgradeNotFound) {
		t.Errorf("FinishMajorUpgrade(missing) error = %v", err)
	}
}

func TestMajorUpgradeRefusedDuringAnotherUpgrade(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	done := MajorUpgrade{ID: "mu_done", DatabaseName: "main", FromVersion: "15", ToVersion: "16", StartedAt: "2026-10-04T00:00:00Z"}
	if err := db.StartMajorUpgrade(ctx, done); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishMajorUpgrade(ctx, done.ID, BackupStatusSucceeded, "", "2026-10-04T00:05:00Z"); err != nil {
		t.Fatal(err)
	}
	run := DBUpgradeRun{ID: "dbu_1", DatabaseName: "main", Engine: EnginePostgres, FromVersion: "16.1", ToVersion: "16.2", Kind: "patch", Source: "manual", State: DBUpgradeStateVerifying, CreatedAt: "2026-10-05T00:00:00Z"}
	if err := db.CreateDBUpgradeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	next := MajorUpgrade{ID: "mu_next", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: "2026-10-05T00:00:00Z"}
	if err := db.StartMajorUpgrade(ctx, next); !errors.Is(err, ErrDBUpgradeActive) {
		t.Errorf("start = %v, want ErrDBUpgradeActive", err)
	}
	if err := db.ReopenMajorUpgradeForRollback(ctx, done); !errors.Is(err, ErrDBUpgradeActive) {
		t.Errorf("reopen = %v, want ErrDBUpgradeActive", err)
	}
	for _, state := range []string{DBUpgradeStateSucceeded, DBUpgradeStateReverted, DBUpgradeStateFailed} {
		run.State = state
		if err := db.UpdateDBUpgradeRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		next.ID = "mu_" + state
		if err := db.StartMajorUpgrade(ctx, next); err != nil {
			t.Errorf("start after %s = %v", state, err)
		}
	}
	if err := db.ReopenMajorUpgradeForRollback(ctx, done); err != nil {
		t.Errorf("reopen after the run ended = %v", err)
	}
}

func TestDeleteRefusedDuringMajorUpgrade(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineMySQL, Version: "8.0"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartMajorUpgrade(ctx, MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", StartedAt: "2026-10-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckDatabaseDeletable(ctx, "main"); !errors.Is(err, ErrDatabaseUpgradeActive) {
		t.Errorf("CheckDatabaseDeletable = %v", err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "main"); !errors.Is(err, ErrDatabaseUpgradeActive) {
		t.Errorf("DeleteDesiredDatabase = %v", err)
	}
	if err := db.FinishMajorUpgrade(ctx, "mu_1", BackupStatusFailed, "x", "2026-10-05T00:01:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "main"); err != nil {
		t.Errorf("delete after the upgrade ended = %v", err)
	}
}

func TestOnlyTheRunnerStartsADatabaseDuringAMajorUpgrade(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if slept, err := db.SleepDatabase(ctx, "main", false, time.Unix(0, 0)); err != nil || !slept {
		t.Fatalf("sleep = %v, %v", slept, err)
	}
	if err := db.StartMajorUpgrade(ctx, MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: "2026-10-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartDatabaseUnlessUpgrading(ctx, "main"); !errors.Is(err, ErrDatabaseUpgradeActive) {
		t.Errorf("start = %v", err)
	}
	if woke, err := db.WakeDatabase(ctx, "main"); woke || !errors.Is(err, ErrDatabaseUpgradeActive) {
		t.Errorf("wake = %v, %v", woke, err)
	}
	run := DBUpgradeRun{ID: "dbu_1", DatabaseName: "main", Engine: EnginePostgres, FromVersion: "16.1", ToVersion: "16.2", Kind: "patch", Source: "auto", State: DBUpgradeStateVerifying, CreatedAt: "2026-10-05T00:00:00Z"}
	if err := db.CreateDBUpgradeRun(ctx, run); !errors.Is(err, ErrDBUpgradeActive) {
		t.Errorf("minor upgrade = %v", err)
	}
	if d, err := db.GetDesiredDatabase(ctx, "main"); err != nil || !d.Suspended {
		t.Fatalf("database = %+v, %v, want it still stopped", d, err)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "main", false); err != nil {
		t.Errorf("the runner's own start = %v", err)
	}
	if err := db.FinishMajorUpgrade(ctx, "mu_1", MajorUpgradeStatusRolledBack, "", "2026-10-05T00:01:00Z"); err != nil {
		t.Fatal(err)
	}
	if u, err := db.GetMajorUpgrade(ctx, "mu_1"); err != nil || u.Phase != "rollback_handover" {
		t.Errorf("upgrade = %+v, %v, want the phase set with the status", u, err)
	}
	if err := db.StartDatabaseUnlessUpgrading(ctx, "main"); err != nil {
		t.Errorf("start after the upgrade = %v", err)
	}
	if err := db.StartDatabaseUnlessUpgrading(ctx, "gone"); !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("start of a missing database = %v", err)
	}
}

func TestMajorUpgradeRefusedDuringARestore(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	const at = "2026-10-05T00:00:00Z"
	if err := db.SaveBackupTarget(ctx, BackupTarget{ID: "tgt", Name: "t", Provider: "aws", Region: "us-east-1", Bucket: "b", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartBackupHistory(ctx, BackupHistory{ID: "b1", DatabaseName: "main", TargetID: "tgt", ObjectKey: "k", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	done := MajorUpgrade{ID: "mu_done", DatabaseName: "main", FromVersion: "15", ToVersion: "16", StartedAt: at}
	if err := db.StartMajorUpgrade(ctx, done); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishMajorUpgrade(ctx, done.ID, BackupStatusSucceeded, "", at); err != nil {
		t.Fatal(err)
	}
	restores := map[string][2]func() error{
		"dump": {
			func() error {
				return db.StartRestoreHistory(ctx, RestoreHistory{ID: "r1", DatabaseName: "main", BackupHistoryID: "b1", StartedAt: at})
			},
			func() error { return db.FinishRestoreHistory(ctx, "r1", BackupStatusFailed, "x", at) },
		},
		"point in time": {
			func() error {
				return db.StartPITRRestoreHistory(ctx, PITRRestoreHistory{ID: "p1", DatabaseName: "main", BaseBackupHistoryID: "bb1", TargetTimestamp: at, StartedAt: at})
			},
			func() error { return db.FinishPITRRestoreHistory(ctx, "p1", BackupStatusFailed, "x", at) },
		},
	}
	next := MajorUpgrade{ID: "mu_next", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: at}
	for name, run := range restores {
		if err := run[0](); err != nil {
			t.Fatal(err)
		}
		if err := db.StartMajorUpgrade(ctx, next); !errors.Is(err, ErrDatabaseRestoreActive) {
			t.Errorf("%s: start = %v", name, err)
		}
		if err := db.ReopenMajorUpgradeForRollback(ctx, done); !errors.Is(err, ErrDatabaseRestoreActive) {
			t.Errorf("%s: rollback = %v", name, err)
		}
		if err := run[1](); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.StartMajorUpgrade(ctx, next); err != nil {
		t.Errorf("start after the restores = %v", err)
	}
}
