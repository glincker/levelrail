package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Standing statuses: idle is empty, applying marks a change not yet re-checked.
const (
	FixitStandingApplying = "applying"
	FixitStandingApplied  = "applied"
	FixitStandingRefused  = "refused"
	FixitStandingStopped  = "stopped"
)

// FixitStanding is one fix's standing approval.
type FixitStanding struct {
	FixID     string
	Enabled   bool
	Status    string
	Message   string
	AppliedAt time.Time
	UpdatedAt time.Time
	UpdatedBy string
}

const fixitStandingCols = `fix_id, enabled, status, message, applied_at, updated_at, updated_by`

func scanFixitStanding(row interface{ Scan(...any) error }) (FixitStanding, error) {
	// ref: 1b1c20536bde
	var s FixitStanding
	var applied, updated string
	if err := row.Scan(&s.FixID, &s.Enabled, &s.Status, &s.Message, &applied, &updated, &s.UpdatedBy); err != nil {
		return FixitStanding{}, err
	}
	s.AppliedAt, _ = time.Parse(time.RFC3339Nano, applied)
	s.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return s, nil
}

// GetFixitStanding returns a fix's approval; a fix never touched is off.
func (db *DB) GetFixitStanding(ctx context.Context, fixID string) (FixitStanding, error) {
	s, err := scanFixitStanding(db.QueryRowContext(ctx, `SELECT `+fixitStandingCols+` FROM fixit_standing WHERE fix_id = ?`, fixID))
	if errors.Is(err, sql.ErrNoRows) {
		return FixitStanding{FixID: fixID}, nil
	}
	if err != nil {
		return FixitStanding{}, fmt.Errorf("store: get fixit standing: %w", err)
	}
	return s, nil
}

// ListFixitStanding returns every stored approval, ordered by fix id.
func (db *DB) ListFixitStanding(ctx context.Context) ([]FixitStanding, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+fixitStandingCols+` FROM fixit_standing ORDER BY fix_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list fixit standing: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []FixitStanding
	for rows.Next() {
		s, err := scanFixitStanding(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan fixit standing: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SetFixitStandingEnabled turns an approval on or off and re-arms a stopped one.
func (db *DB) SetFixitStandingEnabled(ctx context.Context, fixID string, enabled bool, actor string, now time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO fixit_standing (fix_id, enabled, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT(fix_id) DO UPDATE SET enabled = excluded.enabled, status = '', message = '',
		updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		fixID, enabled, now.UTC().Format(time.RFC3339Nano), actor)
	if err != nil {
		return fmt.Errorf("store: set fixit standing: %w", err)
	}
	return nil
}

// SaveFixitStandingRun records a run's state without touching the approval itself,
// so a concurrent disable is never undone.
func (db *DB) SaveFixitStandingRun(ctx context.Context, s FixitStanding) error {
	applied := ""
	if !s.AppliedAt.IsZero() {
		applied = s.AppliedAt.UTC().Format(time.RFC3339Nano)
	}
	_, err := db.ExecContext(ctx, `UPDATE fixit_standing SET status = ?, message = ?, applied_at = ? WHERE fix_id = ?`,
		s.Status, s.Message, applied, s.FixID)
	if err != nil {
		return fmt.Errorf("store: save fixit standing run: %w", err)
	}
	return nil
}
