package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Messages stored on a restore or compose backup whose process ended before it did.
const (
	RunInterruptedMessage      = "interrupted by a control plane restart, run it again"
	RunInterruptedCloneMessage = "interrupted by a control plane restart, run it again with a new name"
)

var interruptedRunTables = []struct{ table, message, settle string }{
	{"restore_history", RunInterruptedMessage, `UPDATE restore_history SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"clone_restores", RunInterruptedCloneMessage, `UPDATE clone_restores SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"volume_clone_restores", RunInterruptedCloneMessage, `UPDATE volume_clone_restores SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
	{"compose_service_backup_runs", RunInterruptedMessage, `UPDATE compose_service_backup_runs SET status = 'failed', error = ?, finished_at = ? WHERE status = 'running'`},
}

// RecoverInterruptedRuns fails restores and compose backups a previous process left running and returns how many
// per table. Only their own goroutine finishes them, so call it at boot before anything can start one.
func (db *DB) RecoverInterruptedRuns(ctx context.Context, now time.Time) (map[string]int64, error) {
	defer db.noteChange(ChangeBackups)
	settled := map[string]int64{}
	var errs []error
	for _, t := range interruptedRunTables {
		res, err := db.ExecContext(ctx, t.settle, t.message, now.UTC().Format(time.RFC3339))
		if err != nil {
			errs = append(errs, fmt.Errorf("store: settle interrupted %s: %w", t.table, err))
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			settled[t.table] = n
		}
	}
	return settled, errors.Join(errs...)
}
