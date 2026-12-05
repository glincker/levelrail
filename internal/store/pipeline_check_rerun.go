package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// GetPipelineRunByCheck returns app's run that posted forge check run checkID.
func (db *DB) GetPipelineRunByCheck(ctx context.Context, app string, checkID int64) (PipelineRun, error) {
	// ref: 8fe647feadc4
	var id string
	err := db.QueryRowContext(ctx, `SELECT c.run_id FROM pipeline_run_checks c JOIN pipeline_runs r ON r.id = c.run_id
		WHERE c.check_id = ? AND r.app_name = ? LIMIT 1`, checkID, app).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineRun{}, ErrPipelineRunNotFound
	}
	if err != nil {
		return PipelineRun{}, fmt.Errorf("store: get pipeline run by check: %w", err)
	}
	return db.GetPipelineRun(ctx, id)
}

// ListCheckedPipelineRunsForCommit returns app's runs of one commit and trigger
// that posted a forge check, newest first.
func (db *DB) ListCheckedPipelineRunsForCommit(ctx context.Context, app, sha, trigger string, limit int) ([]PipelineRun, error) {
	return db.queryCommitRuns(ctx, `SELECT `+pipelineRunCols+` FROM pipeline_runs WHERE app_name = ? AND commit_sha = ? AND trigger_kind = ?
		AND EXISTS (SELECT 1 FROM pipeline_run_checks c WHERE c.run_id = pipeline_runs.id)
		ORDER BY created_at DESC, number DESC LIMIT ?`, app, sha, trigger, limit)
}

// ListPipelineRunsForCommit returns app's runs of one commit, newest first.
func (db *DB) ListPipelineRunsForCommit(ctx context.Context, app, sha string, limit int) ([]PipelineRun, error) {
	return db.queryCommitRuns(ctx, `SELECT `+pipelineRunCols+` FROM pipeline_runs WHERE app_name = ? AND commit_sha = ? ORDER BY created_at DESC, number DESC LIMIT ?`, app, sha, limit)
}

func (db *DB) queryCommitRuns(ctx context.Context, query string, args ...any) ([]PipelineRun, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list pipeline runs for commit: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PipelineRun
	for rows.Next() {
		r, err := scanPipelineRun(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan pipeline run: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
