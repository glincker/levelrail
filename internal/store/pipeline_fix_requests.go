package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrPipelineFixRequestNotFound reports that no fix request was proposed for the run.
var ErrPipelineFixRequestNotFound = errors.New("store: pipeline fix request not found")

// SavePipelineFixRequest stores the fix request body for a run, replacing an earlier one.
func (db *DB) SavePipelineFixRequest(ctx context.Context, runID, body string) error {
	// ref: a5b5315b3050
	_, err := db.ExecContext(ctx,
		`INSERT INTO pipeline_fix_requests (run_id, body, created_at) VALUES (?, ?, ?)
		 ON CONFLICT(run_id) DO UPDATE SET body = excluded.body, created_at = excluded.created_at`,
		runID, body, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: save pipeline fix request %q: %w", runID, err)
	}
	return nil
}

// GetPipelineFixRequest returns the stored fix request body for a run.
func (db *DB) GetPipelineFixRequest(ctx context.Context, runID string) (string, error) {
	var body string
	err := db.QueryRowContext(ctx, `SELECT body FROM pipeline_fix_requests WHERE run_id = ?`, runID).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPipelineFixRequestNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: get pipeline fix request %q: %w", runID, err)
	}
	return body, nil
}
