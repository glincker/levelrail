package store

import (
	"context"
	"testing"
	"time"
)

func TestRetentionExpiresOldFailedBackupsOnly(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	at := func(day int) string { return time.Date(2026, 1, day, 3, 0, 0, 0, time.UTC).Format(time.RFC3339) }
	add := func(id, database, status string, day int) {
		t.Helper()
		if err := db.StartBackupHistory(ctx, BackupHistory{ID: id, DatabaseName: database, TargetID: "t", ObjectKey: id, StartedAt: at(day)}); err != nil {
			t.Fatal(err)
		}
		if status == BackupStatusRunning {
			return
		}
		if err := db.FinishBackupHistory(ctx, id, status, 1, "", "", at(day)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveBackupTarget(ctx, BackupTarget{ID: "t", Name: "t", Provider: "aws", Bucket: "b", CreatedAt: at(1)}); err != nil {
		t.Fatal(err)
	}
	add("snapshot-fail", "main", BackupStatusFailed, 1)
	add("point-fail", "main", BackupStatusFailed, 1)
	for _, q := range []string{
		`INSERT INTO deploy_db_snapshots (id, app, database_name, backup_history_id, status, created_at) VALUES ('s', 'web', 'main', 'snapshot-fail', 'failed', '')`,
		`INSERT INTO project_restore_point_items (point_id, kind, name, backup_history_id, status) VALUES ('p', 'database', 'main', 'point-fail', 'failed')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	add("ok", "main", BackupStatusSucceeded, 1)
	add("running", "main", BackupStatusRunning, 1)
	add("old-fail", "main", BackupStatusFailed, 2)
	add("newest-fail", "main", BackupStatusFailed, 3)
	add("only-fail", "other", BackupStatusFailed, 1)
	for i, id := range []string{"run-old", "run-new"} {
		if err := db.StartComposeServiceBackupRun(ctx, ComposeServiceBackupRun{ID: id, App: "shop", Service: "db", TargetID: "t", ObjectKey: id, StartedAt: at(i + 1)}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishComposeServiceBackupRun(ctx, id, BackupStatusFailed, 0, "", "x", at(i+1)); err != nil {
			t.Fatal(err)
		}
	}

	cutoff := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, table := range []RetentionTable{RetentionFailedBackups, RetentionFailedStackRuns} {
		if n, err := db.RetentionCountOlder(ctx, table, cutoff); err != nil || n != 1 {
			t.Fatalf("%s count = %d, %v, want 1", table, n, err)
		}
		if n, err := db.RetentionDeleteOlder(ctx, table, cutoff, 1); err != nil || n != 1 {
			t.Fatalf("%s deleted = %d, %v, want 1", table, n, err)
		}
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM backup_history WHERE id IN ('ok', 'running', 'newest-fail', 'only-fail', 'snapshot-fail', 'point-fail')`).Scan(&left); err != nil || left != 6 {
		t.Fatalf("kept rows = %d, %v, want 6", left, err)
	}
	pending, err := db.ListBackupTombstones(ctx, 0, 10)
	if err != nil || len(pending) != 2 || pending[0].ObjectKey != "old-fail" || pending[1].ObjectKey != "run-old" {
		t.Fatalf("tombstones = %+v, %v, want the two expired objects", pending, err)
	}
}

func TestRetentionCanceledBackupsKeepNewestFailure(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	for i, id := range []string{"fail", "stop-1", "stop-2"} {
		at := time.Date(2026, 1, i+1, 3, 0, 0, 0, time.UTC)
		if err := db.StartBackupHistory(ctx, BackupHistory{ID: id, DatabaseName: "main", TargetID: target.ID, ObjectKey: id, StartedAt: at.Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
		if id != "fail" {
			if err := db.MarkRunCanceled(ctx, RunKindBackup, id, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.FinishBackupHistory(ctx, id, BackupStatusFailed, 0, "", "x", at.Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	cutoff := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	if n, err := db.RetentionDeleteOlder(ctx, RetentionFailedBackups, cutoff, 10); err != nil || n != 2 {
		t.Fatalf("deleted = %d, %v, want the 2 canceled runs", n, err)
	}
	if _, err := db.GetBackupHistory(ctx, "fail"); err != nil {
		t.Errorf("the newest real failure was pushed out: %v", err)
	}
}
