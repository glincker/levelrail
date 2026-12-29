package store

import (
	"context"
	"fmt"
)

// GetAppAutoHostOptOut reports whether app opted out of its automatic hostname (migrations/3178).
func (db *DB) GetAppAutoHostOptOut(ctx context.Context, app string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_auto_host_optout WHERE app_name = ?`, app).Scan(&n); err != nil {
		return false, fmt.Errorf("store: get auto host opt-out: %w", err)
	}
	return n > 0, nil
}

// SetAppAutoHostOptOut records or clears app's opt-out. Clearing it is the owner's yes, so the
// automatic hostname then also stays beside the app's own domains.
func (db *DB) SetAppAutoHostOptOut(ctx context.Context, app string, optOut bool) error {
	if !optOut {
		if _, err := db.ExecContext(ctx, `DELETE FROM app_auto_host_beside_off WHERE app_name = ?`, app); err != nil {
			return fmt.Errorf("store: allow auto host beside domains: %w", err)
		}
	}
	q := `DELETE FROM app_auto_host_optout WHERE app_name = ?`
	if optOut {
		q = `INSERT OR IGNORE INTO app_auto_host_optout (app_name) VALUES (?)`
	}
	if _, err := db.ExecContext(ctx, q, app); err != nil {
		return fmt.Errorf("store: set auto host opt-out: %w", err)
	}
	return nil
}

// ListAppAutoHostOptOuts returns every opted-out app name.
func (db *DB) ListAppAutoHostOptOuts(ctx context.Context) (map[string]bool, error) {
	return db.autoHostApps(ctx, `SELECT app_name FROM app_auto_host_optout`)
}

// ListAppAutoHostBesideOff returns the apps whose automatic hostname is not served beside their own domains (migrations/4491).
func (db *DB) ListAppAutoHostBesideOff(ctx context.Context) (map[string]bool, error) {
	return db.autoHostApps(ctx, `SELECT app_name FROM app_auto_host_beside_off`)
}

func (db *DB) autoHostApps(ctx context.Context, query string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("store: list auto host opt-outs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var app string
		if err := rows.Scan(&app); err != nil {
			return nil, fmt.Errorf("store: scan auto host opt-out: %w", err)
		}
		out[app] = true
	}
	return out, rows.Err()
}
