package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ComposeUpdatePolicy is a stack's opt-in to unattended image updates.
type ComposeUpdatePolicy struct {
	AppID         string
	Auto          bool
	WindowCron    string
	WindowMinutes int
	LastResult    string
	LastRunAt     string
}

// GetComposeUpdatePolicy returns the zero policy when the stack never saved one.
func (db *DB) GetComposeUpdatePolicy(ctx context.Context, appID string) (ComposeUpdatePolicy, error) {
	// ref: b2942d24a499
	p := ComposeUpdatePolicy{AppID: appID}
	err := db.QueryRowContext(ctx, `SELECT auto_apply, window_cron, window_minutes, last_result, last_run_at FROM compose_update_policies WHERE app_id = ?`, appID).
		Scan(&p.Auto, &p.WindowCron, &p.WindowMinutes, &p.LastResult, &p.LastRunAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ComposeUpdatePolicy{}, fmt.Errorf("get compose update policy: %w", err)
	}
	return p, nil
}

// SetComposeUpdatePolicy saves the opt-in and window, keeping the last run.
func (db *DB) SetComposeUpdatePolicy(ctx context.Context, p ComposeUpdatePolicy) error {
	_, err := db.ExecContext(ctx, `INSERT INTO compose_update_policies (app_id, auto_apply, window_cron, window_minutes) VALUES (?, ?, ?, ?)
		ON CONFLICT(app_id) DO UPDATE SET auto_apply = excluded.auto_apply, window_cron = excluded.window_cron, window_minutes = excluded.window_minutes`,
		p.AppID, p.Auto, p.WindowCron, p.WindowMinutes)
	if err != nil {
		return fmt.Errorf("set compose update policy: %w", err)
	}
	return nil
}

// RecordComposeUpdateRun keeps the outcome of the latest unattended run.
func (db *DB) RecordComposeUpdateRun(ctx context.Context, appID, result string, at time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE compose_update_policies SET last_result = ?, last_run_at = ? WHERE app_id = ?`, result, at.UTC().Format(time.RFC3339), appID)
	if err != nil {
		return fmt.Errorf("record compose update run: %w", err)
	}
	return nil
}

// ListAutoComposeUpdatePolicies returns the stacks with unattended updates on.
func (db *DB) ListAutoComposeUpdatePolicies(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_id FROM compose_update_policies WHERE auto_apply = 1 ORDER BY app_id`)
	if err != nil {
		return nil, fmt.Errorf("list compose update policies: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("list compose update policies: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list compose update policies: %w", err)
	}
	return out, nil
}

// ListFailedComposeUpdatePolicies returns the enabled stacks whose last unattended run failed.
func (db *DB) ListFailedComposeUpdatePolicies(ctx context.Context) ([]ComposeUpdatePolicy, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_id, last_result, last_run_at FROM compose_update_policies WHERE auto_apply = 1 AND last_result LIKE 'failed: %' ORDER BY app_id`)
	if err != nil {
		return nil, fmt.Errorf("list failed compose updates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ComposeUpdatePolicy
	for rows.Next() {
		p := ComposeUpdatePolicy{Auto: true}
		if err := rows.Scan(&p.AppID, &p.LastResult, &p.LastRunAt); err != nil {
			return nil, fmt.Errorf("list failed compose updates: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list failed compose updates: %w", err)
	}
	return out, nil
}
