package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AppAutoPromote is one app's auto-promote switch and its last automatic result.
type AppAutoPromote struct {
	AppName        string
	Enabled        bool
	TargetApp      string
	EnabledByType  string
	EnabledByID    string
	EnabledByName  string
	LastResult     string
	LastDetail     string
	LastTarget     string
	LastRelease    string
	LastApprovalID string
	LastAt         string
}

const appAutoPromoteColumns = `app_name, enabled, target_app, enabled_by_type, enabled_by_id, enabled_by_name,
	last_result, last_detail, last_target, last_release, last_approval_id, last_at`

func scanAppAutoPromote(row interface{ Scan(...any) error }) (AppAutoPromote, error) {
	var a AppAutoPromote
	err := row.Scan(&a.AppName, &a.Enabled, &a.TargetApp, &a.EnabledByType, &a.EnabledByID, &a.EnabledByName,
		&a.LastResult, &a.LastDetail, &a.LastTarget, &a.LastRelease, &a.LastApprovalID, &a.LastAt)
	return a, err
}

// GetAppAutoPromote returns nil when the app never had the switch set.
func (db *DB) GetAppAutoPromote(ctx context.Context, app string) (*AppAutoPromote, error) {
	a, err := scanAppAutoPromote(db.QueryRowContext(ctx, `SELECT `+appAutoPromoteColumns+` FROM app_auto_promote WHERE app_name = ?`, app))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get auto-promote %q: %w", app, err)
	}
	return &a, nil
}

// ListEnabledAppAutoPromotes returns every app with the switch on.
func (db *DB) ListEnabledAppAutoPromotes(ctx context.Context) ([]AppAutoPromote, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+appAutoPromoteColumns+` FROM app_auto_promote WHERE enabled = 1 ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list auto-promote: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppAutoPromote
	for rows.Next() {
		a, err := scanAppAutoPromote(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan auto-promote: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SaveAppAutoPromote sets the switch, its target and who set it; past results are kept.
func (db *DB) SaveAppAutoPromote(ctx context.Context, a AppAutoPromote) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO app_auto_promote (app_name, enabled, target_app, enabled_by_type, enabled_by_id, enabled_by_name, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_name) DO UPDATE SET enabled = excluded.enabled, target_app = excluded.target_app,
			enabled_by_type = excluded.enabled_by_type, enabled_by_id = excluded.enabled_by_id,
			enabled_by_name = excluded.enabled_by_name, updated_at = excluded.updated_at`,
		a.AppName, a.Enabled, a.TargetApp, a.EnabledByType, a.EnabledByID, a.EnabledByName, FormatAuditTime(time.Now()))
	if err != nil {
		return fmt.Errorf("store: save auto-promote %q: %w", a.AppName, err)
	}
	return nil
}

// AutoPromoteReleaseSeen reports whether release was already handled for app.
func (db *DB) AutoPromoteReleaseSeen(ctx context.Context, app, release string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_auto_promote_releases WHERE app_name = ? AND release_id = ?`, app, release).Scan(&n); err != nil {
		return false, fmt.Errorf("store: auto-promote release %q: %w", app, err)
	}
	return n > 0, nil
}

// ClaimAutoPromoteRelease takes release for app once; false when already taken or the switch is off.
func (db *DB) ClaimAutoPromoteRelease(ctx context.Context, app, release string) (bool, error) {
	res, err := db.ExecContext(ctx, `
		INSERT OR IGNORE INTO app_auto_promote_releases (app_name, release_id, claimed_at)
		SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM app_auto_promote WHERE app_name = ? AND enabled = 1)`,
		app, release, FormatAuditTime(time.Now()), app)
	if err != nil {
		return false, fmt.Errorf("store: claim auto-promote release %q: %w", app, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: claim auto-promote release %q: %w", app, err)
	}
	return n == 1, nil
}

// SetAppAutoPromoteResult records the outcome of the last automatic promotion.
func (db *DB) SetAppAutoPromoteResult(ctx context.Context, a AppAutoPromote) error {
	_, err := db.ExecContext(ctx, `
		UPDATE app_auto_promote SET last_result = ?, last_detail = ?, last_target = ?, last_release = ?,
			last_approval_id = ?, last_at = ? WHERE app_name = ?`,
		a.LastResult, a.LastDetail, a.LastTarget, a.LastRelease, a.LastApprovalID, a.LastAt, a.AppName)
	if err != nil {
		return fmt.Errorf("store: set auto-promote result %q: %w", a.AppName, err)
	}
	return nil
}
