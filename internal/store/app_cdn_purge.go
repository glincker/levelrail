package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// GetAppPurgeOnDeploy reports whether the app purges the CDN cache after deploy; on unless it opted out.
func (db *DB) GetAppPurgeOnDeploy(ctx context.Context, app string) (bool, error) {
	// ref: 631511baa57d
	var v int
	err := db.reader().QueryRowContext(ctx, `SELECT purge_on_deploy FROM app_cdn_purge_settings WHERE app_name = ?`, app).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return true, fmt.Errorf("store: get app purge on deploy %s: %w", app, err)
	}
	return v != 0, nil
}

// SetAppPurgeOnDeploy stores the opt-in flag for app.
func (db *DB) SetAppPurgeOnDeploy(ctx context.Context, app string, on bool, actor string) error {
	v := 0
	if on {
		v = 1
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO app_cdn_purge_settings (app_name, purge_on_deploy, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (app_name) DO UPDATE SET purge_on_deploy = excluded.purge_on_deploy, updated_at = excluded.updated_at, updated_by = excluded.updated_by
	`, app, v, time.Now().UTC().Format(time.RFC3339), actor)
	if err != nil {
		return fmt.Errorf("store: set app purge on deploy %s: %w", app, err)
	}
	return nil
}
