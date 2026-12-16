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
	// ref: 138011ce9d99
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

// AutoPromoteReleaseSeen reports whether release may no longer be taken for app:
// it is done, being worked on, or out of attempts.
func (db *DB) AutoPromoteReleaseSeen(ctx context.Context, app, release string, maxAttempts int) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_auto_promote_releases
		WHERE app_name = ? AND release_id = ? AND (state <> 'retry' OR attempts >= ?)`, app, release, maxAttempts).Scan(&n); err != nil {
		return false, fmt.Errorf("store: auto-promote release %q: %w", app, err)
	}
	return n > 0, nil
}

// ClaimAutoPromoteRelease takes c.LastRelease and records the claim as the last
// result in one transaction; false when already taken or the switch is off.
func (db *DB) ClaimAutoPromoteRelease(ctx context.Context, c AppAutoPromote, maxAttempts int) (bool, error) {
	fail := func(err error) (bool, error) {
		return false, fmt.Errorf("store: claim auto-promote release %q: %w", c.AppName, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO app_auto_promote_releases (app_name, release_id, claimed_at)
		SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM app_auto_promote WHERE app_name = ? AND enabled = 1)
		ON CONFLICT(app_name, release_id) DO UPDATE SET state = 'claimed', attempts = attempts + 1, claimed_at = excluded.claimed_at
			WHERE app_auto_promote_releases.state = 'retry' AND app_auto_promote_releases.attempts < ?`,
		c.AppName, c.LastRelease, FormatAuditTime(time.Now()), c.AppName, maxAttempts)
	if err != nil {
		return fail(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fail(err)
	}
	if n != 1 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, setAutoPromoteResultSQL,
		c.LastResult, c.LastDetail, c.LastTarget, c.LastRelease, c.LastApprovalID, c.LastAt, c.AppName); err != nil {
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return true, nil
}

// FinishAutoPromoteRelease closes a claim: done for good, or open for a retry.
func (db *DB) FinishAutoPromoteRelease(ctx context.Context, app, release string, done bool) error {
	state := "retry"
	if done {
		state = "done"
	}
	if _, err := db.ExecContext(ctx, `UPDATE app_auto_promote_releases SET state = ? WHERE app_name = ? AND release_id = ?`, state, app, release); err != nil {
		return fmt.Errorf("store: finish auto-promote release %q: %w", app, err)
	}
	return nil
}

// AddAutoPromoteReleasePeople records who is behind release as it runs on app.
func (db *DB) AddAutoPromoteReleasePeople(ctx context.Context, app, release string, userIDs []string) error {
	for _, id := range userIDs {
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO app_auto_promote_release_people (app_name, release_id, user_id) VALUES (?, ?, ?)`, app, release, id); err != nil {
			return fmt.Errorf("store: add auto-promote release people %q: %w", app, err)
		}
	}
	return nil
}

// ListAutoPromoteReleasePeople returns who is behind release on app.
func (db *DB) ListAutoPromoteReleasePeople(ctx context.Context, app, release string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT user_id FROM app_auto_promote_release_people WHERE app_name = ? AND release_id = ?`, app, release)
	if err != nil {
		return nil, fmt.Errorf("store: list auto-promote release people %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan auto-promote release people: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// AddDeployApprovalCoRequesters bars more people from deciding an approval.
func (db *DB) AddDeployApprovalCoRequesters(ctx context.Context, approvalID string, userIDs []string) error {
	for _, id := range userIDs {
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO deploy_approval_co_requesters (approval_id, user_id) VALUES (?, ?)`, approvalID, id); err != nil {
			return fmt.Errorf("store: add co-requester %q: %w", approvalID, err)
		}
	}
	return nil
}

// IsDeployApprovalCoRequester reports whether userID is barred from approvalID.
func (db *DB) IsDeployApprovalCoRequester(ctx context.Context, approvalID, userID string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deploy_approval_co_requesters WHERE approval_id = ? AND user_id = ?`, approvalID, userID).Scan(&n); err != nil {
		return false, fmt.Errorf("store: co-requester %q: %w", approvalID, err)
	}
	return n > 0, nil
}

const setAutoPromoteResultSQL = `UPDATE app_auto_promote SET last_result = ?, last_detail = ?, last_target = ?, last_release = ?,
	last_approval_id = ?, last_at = ? WHERE app_name = ?`

// SetAppAutoPromoteResult records the outcome of the last automatic promotion.
func (db *DB) SetAppAutoPromoteResult(ctx context.Context, a AppAutoPromote) error {
	_, err := db.ExecContext(ctx, setAutoPromoteResultSQL,
		a.LastResult, a.LastDetail, a.LastTarget, a.LastRelease, a.LastApprovalID, a.LastAt, a.AppName)
	if err != nil {
		return fmt.Errorf("store: set auto-promote result %q: %w", a.AppName, err)
	}
	return nil
}
