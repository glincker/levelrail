package store

import (
	"context"
	"testing"
	"time"
)

func TestRecoverInterruptedRuns(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	const at = "2026-08-15T03:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Only the run rows matter here, so the target and backup they reference are left out.
	exec(`PRAGMA foreign_keys = OFF`)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.StartRestoreHistory(ctx, RestoreHistory{ID: "r1", DatabaseName: "main", BackupHistoryID: "b", StartedAt: at}))
	must(db.StartRestoreHistory(ctx, RestoreHistory{ID: "done", DatabaseName: "main", BackupHistoryID: "b", StartedAt: at}))
	must(db.FinishRestoreHistory(ctx, "done", BackupStatusSucceeded, "", at))
	must(db.StartCloneRestore(ctx, CloneRestore{ID: "r1", SourceDatabaseName: "main", NewDatabaseName: "copy", BackupHistoryID: "b", StartedAt: at}))
	must(db.StartVolumeCloneRestore(ctx, VolumeCloneRestore{ID: "r1", SourceServiceName: "web", SourceVolumeName: "data", NewVolumeName: "copy", BackupHistoryID: "b", StartedAt: at}))
	must(db.StartComposeServiceBackupRun(ctx, ComposeServiceBackupRun{ID: "r1", App: "shop", Service: "db", TargetID: "t", StartedAt: at}))

	must(db.StartPITRRestoreHistory(ctx, PITRRestoreHistory{ID: "r1", DatabaseName: "main", BaseBackupHistoryID: "b", StartedAt: at}))
	must(db.StartPITRRestoreHistory(ctx, PITRRestoreHistory{ID: "clone", DatabaseName: "main", BaseBackupHistoryID: "b", StartedAt: at, Error: PITRCloneNotePrefix + "copy: filling"}))
	must(db.StartBaseBackupHistory(ctx, BaseBackupHistory{ID: "r1", DatabaseName: "main", TargetID: "t", StartedAt: at}))
	must(db.StartBackupDrill(ctx, BackupDrill{ID: "r1", BackupHistoryID: "b", ResourceKind: "database", StartedAt: at}))

	must(db.StartBackupVerification(ctx, BackupVerification{ID: "r1", BackupHistoryID: "b", StartedAt: at}))
	must(db.SavePredeploySnapshot(ctx, PredeploySnapshot{ID: "r1", App: "shop", DatabaseName: "main", Status: PredeploySnapshotSucceeded, CreatedAt: at}))
	must(db.SetPredeploySnapshotRestore(ctx, "r1", "main-restored", PredeployRestoreRunning, ""))

	settled, err := db.RecoverInterruptedRuns(ctx, time.Now())
	must(err)
	for _, table := range interruptedRunTables {
		if settled[table.table] != 1 {
			t.Errorf("%s settled = %d, want 1", table.table, settled[table.table])
		}
		var status, msg, finished string
		must(db.QueryRowContext(ctx, `SELECT status, error, finished_at FROM `+table.table+` WHERE id = 'r1'`).Scan(&status, &msg, &finished)) //nolint:gosec // table names are constants
		if status != BackupStatusFailed || msg != table.message || finished == "" {
			t.Errorf("%s = %q %q %q", table.table, status, msg, finished)
		}
	}
	var status, restoreErr string
	must(db.QueryRowContext(ctx, `SELECT restore_status, restore_error FROM deploy_db_snapshots WHERE id = 'r1'`).Scan(&status, &restoreErr))
	if settled["deploy_db_snapshots"] != 1 || status != PredeployRestoreFailed || restoreErr != RunInterruptedMessage {
		t.Errorf("snapshot restore = %q %q", status, restoreErr)
	}
	must(db.QueryRowContext(ctx, `SELECT status FROM restore_history WHERE id = 'done'`).Scan(&status))
	if status != BackupStatusSucceeded {
		t.Errorf("finished restore became %q", status)
	}
	must(db.QueryRowContext(ctx, `SELECT status FROM pitr_restore_history WHERE id = 'clone'`).Scan(&status))
	if status != BackupStatusRunning {
		t.Errorf("clone left to its own recovery became %q", status)
	}
}
