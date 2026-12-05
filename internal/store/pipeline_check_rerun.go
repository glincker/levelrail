package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// GetPipelineRunByCheck returns app's run that posted forge check run checkID.
func (db *DB) GetPipelineRunByCheck(ctx context.Context, app string, checkID int64) (PipelineRun, error) {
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

// ListPipelineRunsForCommit returns app's runs of one commit, newest first.
func (db *DB) ListPipelineRunsForCommit(ctx context.Context, app, sha string, limit int) ([]PipelineRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+pipelineRunCols+` FROM pipeline_runs WHERE app_name = ? AND commit_sha = ? ORDER BY created_at DESC, number DESC LIMIT ?`, app, sha, limit)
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
