package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Automatic base image rebuild states. Running covers the build, the rollout and the health check.
const (
	BaseRebuildRunning    = "running"
	BaseRebuildApplied    = "applied"
	BaseRebuildRolledBack = "rolled_back"
	BaseRebuildFailed     = "failed"
	BaseRebuildSuperseded = "superseded"
	// BaseRebuildInconclusive is a rebuild that stayed live but could not be checked.
	BaseRebuildInconclusive = "inconclusive"
)

// BaseImageAutoRebuild is one app's opt-in and its last automatic rebuild.
type BaseImageAutoRebuild struct {
	AppName string
	Enabled bool
	Status  string
	// Reason is a code that says why Status was reached.
	Reason string
	// Target names the fixed base digests, so a fix that was rolled back is not tried again.
	Target            string
	AttemptID         string
	RollbackAttemptID string
	StartedAt         time.Time
	VerifyUntil       time.Time
	FinishedAt        time.Time
}

const baseAutoRebuildColumns = `app_name, enabled, status, reason, target, attempt_id, rollback_attempt_id, started_at, verify_until, finished_at`

func scanBaseAutoRebuild(scan func(...any) error) (BaseImageAutoRebuild, error) {
	// ref: 8da40f71688f
	var r BaseImageAutoRebuild
	var started, verify, finished string
	if err := scan(&r.AppName, &r.Enabled, &r.Status, &r.Reason, &r.Target, &r.AttemptID, &r.RollbackAttemptID, &started, &verify, &finished); err != nil {
		return r, err
	}
	for _, p := range []struct {
		raw string
		dst *time.Time
	}{{started, &r.StartedAt}, {verify, &r.VerifyUntil}, {finished, &r.FinishedAt}} {
		if p.raw == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, p.raw)
		if err != nil {
			return r, fmt.Errorf("store: base image auto rebuild time for %q: %w", r.AppName, err)
		}
		*p.dst = t
	}
	return r, nil
}

// GetBaseImageAutoRebuild returns app's state; a missing row means off.
func (db *DB) GetBaseImageAutoRebuild(ctx context.Context, app string) (BaseImageAutoRebuild, error) {
	row := db.QueryRowContext(ctx, `SELECT `+baseAutoRebuildColumns+` FROM base_image_auto_rebuilds WHERE app_name = ?`, app)
	r, err := scanBaseAutoRebuild(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return BaseImageAutoRebuild{AppName: app}, nil
	}
	if err != nil {
		return r, fmt.Errorf("store: get base image auto rebuild %q: %w", app, err)
	}
	return r, nil
}

// ListBaseImageAutoRebuilds returns every row, the app rebuilt longest ago first.
func (db *DB) ListBaseImageAutoRebuilds(ctx context.Context) ([]BaseImageAutoRebuild, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+baseAutoRebuildColumns+` FROM base_image_auto_rebuilds ORDER BY started_at, app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list base image auto rebuilds: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BaseImageAutoRebuild
	for rows.Next() {
		r, err := scanBaseAutoRebuild(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan base image auto rebuild: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list base image auto rebuilds: %w", err)
	}
	return out, nil
}

// SetBaseImageAutoRebuild switches automatic rebuilds on or off for app; the last run is kept.
func (db *DB) SetBaseImageAutoRebuild(ctx context.Context, app string, enabled bool) error {
	_, err := db.ExecContext(ctx, `INSERT INTO base_image_auto_rebuilds (app_name, enabled) VALUES (?, ?)
		ON CONFLICT(app_name) DO UPDATE SET enabled = excluded.enabled`, app, enabled)
	if err != nil {
		return fmt.Errorf("store: set base image auto rebuild %q: %w", app, err)
	}
	return nil
}

// SaveBaseImageAutoRebuildRun stores the run fields. It never writes the opt-in
// and never recreates the row of a deleted app.
func (db *DB) SaveBaseImageAutoRebuildRun(ctx context.Context, r BaseImageAutoRebuild) error {
	_, err := db.ExecContext(ctx, `UPDATE base_image_auto_rebuilds SET status = ?, reason = ?, target = ?, attempt_id = ?,
		rollback_attempt_id = ?, started_at = ?, verify_until = ?, finished_at = ? WHERE app_name = ?`,
		r.Status, r.Reason, r.Target, r.AttemptID, r.RollbackAttemptID,
		formatBaseTime(r.StartedAt), formatBaseTime(r.VerifyUntil), formatBaseTime(r.FinishedAt), r.AppName)
	if err != nil {
		return fmt.Errorf("store: save base image auto rebuild %q: %w", r.AppName, err)
	}
	return nil
}
