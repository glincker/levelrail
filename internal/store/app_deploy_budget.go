package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// GetAppDeployBudget returns app's deploy time budget in seconds, 0 when none is set.
func (db *DB) GetAppDeployBudget(ctx context.Context, app string) (int64, error) {
	// ref: acd8d0febe7d
	var seconds int64
	err := db.QueryRowContext(ctx, `SELECT budget_seconds FROM app_deploy_budgets WHERE app_name = ?`, app).Scan(&seconds)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("store: get deploy budget %q: %w", app, err)
	}
	return seconds, nil
}

// SetAppDeployBudget sets app's budget; 0 or less removes it.
func (db *DB) SetAppDeployBudget(ctx context.Context, app string, seconds int64) error {
	var err error
	if seconds <= 0 {
		_, err = db.ExecContext(ctx, `DELETE FROM app_deploy_budgets WHERE app_name = ?`, app)
	} else {
		_, err = db.ExecContext(ctx, `
			INSERT INTO app_deploy_budgets (app_name, budget_seconds, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(app_name) DO UPDATE SET budget_seconds = excluded.budget_seconds, updated_at = excluded.updated_at`,
			app, seconds, FormatAuditTime(time.Now()))
	}
	if err != nil {
		return fmt.Errorf("store: set deploy budget %q: %w", app, err)
	}
	return nil
}

// ListAppDeployBudgets returns every app with a budget, in seconds.
func (db *DB) ListAppDeployBudgets(ctx context.Context) (map[string]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_name, budget_seconds FROM app_deploy_budgets`)
	if err != nil {
		return nil, fmt.Errorf("store: list deploy budgets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var app string
		var seconds int64
		if err := rows.Scan(&app, &seconds); err != nil {
			return nil, fmt.Errorf("store: scan deploy budget: %w", err)
		}
		out[app] = seconds
	}
	return out, rows.Err()
}
