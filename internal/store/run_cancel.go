package store

import (
	"context"
	"fmt"
	"time"
)

// Statuses a canceled run reads as. Never write them: the row holds failed plus canceled_at.
const (
	BackupStatusCanceled = "canceled"
	DrillStatusCanceled  = "canceled"
)

// RunKind names which history a backup, restore or drill run belongs to.
type RunKind string

// Run kinds.
const (
	RunKindBackup  RunKind = "backup"
	RunKindRestore RunKind = "restore"
	RunKindDrill   RunKind = "drill"
)

// runCanceled matches canceled rows. A run that finished anyway stays succeeded.
const runCanceled = `(canceled_at != '' AND status = 'failed')`

// runStatusColumn reads a canceled row as canceled.
const runStatusColumn = `CASE WHEN ` + runCanceled + ` THEN 'canceled' ELSE status END`

// MarkRunCanceled records that a person canceled a run. Call it before the run is finished as failed.
func (db *DB) MarkRunCanceled(ctx context.Context, kind RunKind, id string, at time.Time) error {
	// ref: d0d5a0ac1816
	defer db.noteChange(ChangeBackups)
	var query string
	switch kind {
	case RunKindBackup:
		query = `UPDATE backup_history SET canceled_at = ? WHERE id = ?`
	case RunKindRestore:
		query = `UPDATE restore_history SET canceled_at = ? WHERE id = ?`
	case RunKindDrill:
		query = `UPDATE backup_drills SET canceled_at = ? WHERE id = ?`
	default:
		return fmt.Errorf("store: mark run canceled: unknown kind %q", kind)
	}
	res, err := db.ExecContext(ctx, query, at.UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("store: mark %s %q canceled: %w", kind, id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: mark %s %q canceled: not found", kind, id)
	}
	return nil
}
