package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/secretmask"
)

// ErrPipelineRunActive means a run cannot be reopened because it is still queued or running.
var ErrPipelineRunActive = errors.New("store: pipeline run is still active")

// ReopenPipelineRun moves a finished run back to running and resets the
// named jobs and their steps to pending, so only those jobs run again.
// Other jobs keep their status and outputs.
func (db *DB) ReopenPipelineRun(ctx context.Context, runID string, jobIDs []string, reason string) error {
	defer db.noteChange(ChangePipelines)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: reopen pipeline run %q: %w", runID, err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE pipeline_runs SET status = 'running', reason = ?, finished_at = NULL, cancel_requested = 0
		WHERE id = ? AND status IN ('succeeded', 'failed', 'cancelled')
	`, secretmask.Mask(reason), runID)
	if err != nil {
		return fmt.Errorf("store: reopen pipeline run %q: %w", runID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var status string
		if qerr := tx.QueryRowContext(ctx, `SELECT status FROM pipeline_runs WHERE id = ?`, runID).Scan(&status); qerr != nil {
			return ErrPipelineRunNotFound
		}
		return ErrPipelineRunActive
	}
	for _, id := range jobIDs {
		if _, err := tx.ExecContext(ctx, `
			UPDATE pipeline_jobs SET status = 'pending', reason = '', attempt = 0, outputs = '{}', cache_json = '', main_status = '', main_reason = '', started_at = NULL, finished_at = NULL
			WHERE id = ? AND run_id = ?
		`, id, runID); err != nil {
			return fmt.Errorf("store: reset pipeline job %q: %w", id, err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE pipeline_steps SET status = 'pending', reason = '', exit_code = NULL, attempt = 0, started_at = NULL, finished_at = NULL
			WHERE job_id = ?
		`, id); err != nil {
			return fmt.Errorf("store: reset pipeline steps of %q: %w", id, err)
		}
	}
	return tx.Commit()
}
