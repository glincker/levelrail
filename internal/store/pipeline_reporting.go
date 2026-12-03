package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrPipelineStatusLinkNotFound covers unknown, expired and revoked links alike.
var ErrPipelineStatusLinkNotFound = errors.New("store: pipeline status link not found")

// GetPipelineRunCheck returns the forge check recorded for a run (jobKey "") or one job.
func (db *DB) GetPipelineRunCheck(ctx context.Context, runID, jobKey string) (id int64, fingerprint string, err error) {
	// ref: 0a57e079dd3e
	err = db.QueryRowContext(ctx, `SELECT check_id, fingerprint FROM pipeline_run_checks WHERE run_id = ? AND job_key = ?`, runID, jobKey).Scan(&id, &fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", fmt.Errorf("store: get pipeline run check: %w", err)
	}
	return id, fingerprint, nil
}

// SetPipelineRunCheck records the forge check of a run or job.
func (db *DB) SetPipelineRunCheck(ctx context.Context, runID, jobKey string, id int64, fingerprint string) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO pipeline_run_checks (run_id, job_key, check_id, fingerprint) VALUES (?, ?, ?, ?)
		ON CONFLICT (run_id, job_key) DO UPDATE SET check_id = excluded.check_id, fingerprint = excluded.fingerprint`,
		runID, jobKey, id, fingerprint); err != nil {
		return fmt.Errorf("store: set pipeline run check: %w", err)
	}
	return nil
}

// GetPipelinePRComment returns the sticky comment of a pull request, id 0 when none.
func (db *DB) GetPipelinePRComment(ctx context.Context, app string, pr int) (id int64, fingerprint string, err error) {
	err = db.QueryRowContext(ctx, `SELECT comment_id, fingerprint FROM pipeline_pr_comments WHERE app_name = ? AND pr_number = ?`, app, pr).Scan(&id, &fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", fmt.Errorf("store: get pipeline pr comment: %w", err)
	}
	return id, fingerprint, nil
}

// SetPipelinePRComment records the sticky comment of a pull request.
func (db *DB) SetPipelinePRComment(ctx context.Context, app string, pr int, id int64, fingerprint string) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO pipeline_pr_comments (app_name, pr_number, comment_id, fingerprint) VALUES (?, ?, ?, ?)
		ON CONFLICT (app_name, pr_number) DO UPDATE SET comment_id = excluded.comment_id, fingerprint = excluded.fingerprint`,
		app, pr, id, fingerprint); err != nil {
		return fmt.Errorf("store: set pipeline pr comment: %w", err)
	}
	return nil
}

// ListPipelineRunsForPR returns an app's runs of one pull request, newest first.
func (db *DB) ListPipelineRunsForPR(ctx context.Context, app string, pr, limit int) ([]PipelineRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+pipelineRunCols+` FROM pipeline_runs WHERE app_name = ? AND pr_number = ? ORDER BY created_at DESC, number DESC LIMIT ?`, app, pr, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list pipeline runs for pr: %w", err)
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

// TailPipelineJobLogs returns the last n log lines of one job, oldest first.
func (db *DB) TailPipelineJobLogs(ctx context.Context, runID, jobKey string, n int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT line FROM pipeline_logs WHERE run_id = ? AND job_key = ? ORDER BY id DESC LIMIT ?`, runID, jobKey, n)
	if err != nil {
		return nil, fmt.Errorf("store: tail pipeline logs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, fmt.Errorf("store: scan pipeline log line: %w", err)
		}
		out = append([]string{l}, out...)
	}
	return out, rows.Err()
}

// CreatePipelineStatusLink stores the hash of a new status link for a run.
func (db *DB) CreatePipelineStatusLink(ctx context.Context, tokenHash, runID, by string, now, expires time.Time) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO pipeline_status_links (token_hash, run_id, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		tokenHash, runID, by, formatTime(now), formatTime(expires)); err != nil {
		return fmt.Errorf("store: create pipeline status link: %w", err)
	}
	return nil
}

// ResolvePipelineStatusLink returns the run and expiry of a live link.
func (db *DB) ResolvePipelineStatusLink(ctx context.Context, tokenHash string, now time.Time) (string, time.Time, error) {
	var runID, expires string
	err := db.QueryRowContext(ctx, `SELECT run_id, expires_at FROM pipeline_status_links WHERE token_hash = ? AND revoked_at IS NULL`, tokenHash).Scan(&runID, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, ErrPipelineStatusLinkNotFound
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("store: resolve pipeline status link: %w", err)
	}
	until, err := time.Parse(time.RFC3339Nano, expires)
	if err != nil || !now.Before(until) {
		return "", time.Time{}, ErrPipelineStatusLinkNotFound
	}
	return runID, until, nil
}

// RevokePipelineStatusLinks revokes every live link of a run.
func (db *DB) RevokePipelineStatusLinks(ctx context.Context, runID string, now time.Time) (int64, error) {
	res, err := db.ExecContext(ctx, `UPDATE pipeline_status_links SET revoked_at = ? WHERE run_id = ? AND revoked_at IS NULL`, formatTime(now), runID)
	if err != nil {
		return 0, fmt.Errorf("store: revoke pipeline status links: %w", err)
	}
	return res.RowsAffected()
}
