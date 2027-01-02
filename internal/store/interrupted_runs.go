package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Messages stored on a run whose process ended before it did.
const (
	RunInterruptedMessage      = "interrupted by a control plane restart, run it again"
	RunInterruptedCloneMessage = "interrupted by a control plane restart, run it again with a new name"
)

// PITRCloneNotePrefix starts the note on a running point-in-time clone. The clone recovery
// fails those itself, after removing what the clone created.
const PITRCloneNotePrefix = "clone into new database "

var interruptedRunTables = []struct{ table, message, settle string }{
	{"restore_history", RunInterruptedMessage, `UPDATE restore_history SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"clone_restores", RunInterruptedCloneMessage, `UPDATE clone_restores SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"volume_clone_restores", RunInterruptedCloneMessage, `UPDATE volume_clone_restores SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"compose_service_backup_runs", RunInterruptedMessage, `UPDATE compose_service_backup_runs SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"pitr_restore_history", RunInterruptedMessage, `UPDATE pitr_restore_history SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running' AND error NOT LIKE '` + PITRCloneNotePrefix + `%'`},
	{"base_backup_history", RunInterruptedMessage, `UPDATE base_backup_history SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"backup_drills", RunInterruptedMessage, `UPDATE backup_drills SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"backup_verification", RunInterruptedMessage, `UPDATE backup_verification SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
}

// RecoverInterruptedRuns fails restores, backups and drills a previous process left running and returns how many
// per table. Only their own goroutine finishes them, so call it at boot before anything can start one.
func (db *DB) RecoverInterruptedRuns(ctx context.Context, now time.Time) (map[string]int64, error) {
	defer db.noteChange(ChangeBackups)
	settled := map[string]int64{}
	var errs []error
	// First, because the plain texts below would hide that an app is still stopped.
	restoresErr := db.settleCutOffRestores(ctx, now, settled)
	pausedErr := db.settlePausedRestores(ctx)
	if err := errors.Join(restoresErr, pausedErr, db.settleCutOffMoves(ctx, now, settled)); err != nil {
		errs = append(errs, err)
	}
	for _, t := range interruptedRunTables {
		settle := t.settle
		if restoresErr != nil && t.table == "restore_history" {
			// Left running they still hold their app, and the next start settles them.
			settle += ` AND resource_kind != 'volume'`
		}
		if pausedErr != nil && t.table == "restore_history" {
			settle += ` AND id NOT IN (SELECT restore_id FROM restore_app_pauses WHERE state = 'paused')`
		}
		res, err := db.ExecContext(ctx, settle, t.message, now.UTC().Format(time.RFC3339))
		if err != nil {
			errs = append(errs, fmt.Errorf("store: settle interrupted %s: %w", t.table, err))
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			settled[t.table] += n
		}
	}
	if err := db.settleSnapshotRestores(ctx, settled); err != nil {
		errs = append(errs, err)
	}
	return settled, errors.Join(errs...)
}

// settleSnapshotRestores is separate because a snapshot keeps its restore outcome in its own columns.
func (db *DB) settleSnapshotRestores(ctx context.Context, settled map[string]int64) error {
	res, err := db.ExecContext(ctx, `UPDATE deploy_db_snapshots SET restore_status = ?, restore_error = ? WHERE restore_status = ?`,
		PredeployRestoreFailed, RunInterruptedMessage, PredeployRestoreRunning)
	if err != nil {
		return fmt.Errorf("store: settle interrupted deploy_db_snapshots: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		settled["deploy_db_snapshots"] += n
	}
	return nil
}
