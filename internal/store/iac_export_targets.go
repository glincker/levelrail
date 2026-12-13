package store

import (
	"context"
	"fmt"
	"time"
)

// IaCExportTarget is the repository file an app was exported to, plus the last
// drift verdict the scheduled check recorded for it.
type IaCExportTarget struct {
	App       string
	Repo      string
	Path      string
	Base      string
	State     string
	HeadSHA   string
	CheckedAt time.Time
}

// SetIaCExportTarget records the export target; a changed target resets the verdict.
func (db *DB) SetIaCExportTarget(ctx context.Context, t IaCExportTarget) error {
	// ref: ef58368ee689
	now := fmtLockTime(time.Now())
	_, err := db.ExecContext(ctx, `INSERT INTO iac_export_targets (app, repo, path, base, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(app) DO UPDATE SET
			state = CASE WHEN repo = excluded.repo AND path = excluded.path AND base = excluded.base THEN state ELSE '' END,
			repo = excluded.repo, path = excluded.path, base = excluded.base, updated_at = excluded.updated_at`,
		t.App, t.Repo, t.Path, t.Base, now)
	if err != nil {
		return fmt.Errorf("store: set iac export target: %w", err)
	}
	return nil
}

// ListIaCExportTargets returns every recorded target, ordered by app.
func (db *DB) ListIaCExportTargets(ctx context.Context) ([]IaCExportTarget, error) {
	rows, err := db.QueryContext(ctx, `SELECT app, repo, path, base, state, head_sha, checked_at FROM iac_export_targets ORDER BY app`)
	if err != nil {
		return nil, fmt.Errorf("store: list iac export targets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []IaCExportTarget
	for rows.Next() {
		var t IaCExportTarget
		var checked string
		if err := rows.Scan(&t.App, &t.Repo, &t.Path, &t.Base, &t.State, &t.HeadSHA, &checked); err != nil {
			return nil, fmt.Errorf("store: scan iac export target: %w", err)
		}
		t.CheckedAt, _ = time.Parse(time.RFC3339Nano, checked)
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetIaCDriftResult stores the verdict of one check.
func (db *DB) SetIaCDriftResult(ctx context.Context, app, state, headSHA string, at time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE iac_export_targets SET state = ?, head_sha = ?, checked_at = ? WHERE app = ?`,
		state, headSHA, fmtLockTime(at), app)
	if err != nil {
		return fmt.Errorf("store: set iac drift result: %w", err)
	}
	return nil
}

// DeleteIaCExportTarget forgets an app's target, for example after the app is removed.
func (db *DB) DeleteIaCExportTarget(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM iac_export_targets WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: delete iac export target: %w", err)
	}
	return nil
}
