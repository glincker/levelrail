package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Automatic resource advisor change states.
const (
	AdvisorAutoVerifying  = "verifying"
	AdvisorAutoApplied    = "applied"
	AdvisorAutoReverted   = "reverted"
	AdvisorAutoFailed     = "failed"
	AdvisorAutoSuperseded = "superseded"
	// AdvisorAutoInconclusive is a change that stayed in place but could not be checked.
	AdvisorAutoInconclusive = "inconclusive"
)

// AdvisorAutoApply is one app's automatic change state.
type AdvisorAutoApply struct {
	AppName      string
	OptOut       bool
	Status       string
	Dimension    string
	Before       int64
	After        int64
	AppliedAt    time.Time
	VerifyUntil  time.Time
	BackoffUntil time.Time
	Failures     int
	Message      string
	// Attempts counts failed verify or revert passes of the change in flight.
	Attempts int
}

const advisorAutoColumns = `app_name, opt_out, status, dimension, before_value, after_value, applied_at, verify_until, backoff_until, failures, message, attempts`

func advisorAutoTime(t time.Time) string {
	// ref: 51f3b26ebef3
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func scanAdvisorAuto(scan func(...any) error) (AdvisorAutoApply, error) {
	var a AdvisorAutoApply
	var applied, verify, backoff string
	if err := scan(&a.AppName, &a.OptOut, &a.Status, &a.Dimension, &a.Before, &a.After, &applied, &verify, &backoff, &a.Failures, &a.Message, &a.Attempts); err != nil {
		return a, err
	}
	for _, p := range []struct {
		raw string
		dst *time.Time
	}{{applied, &a.AppliedAt}, {verify, &a.VerifyUntil}, {backoff, &a.BackoffUntil}} {
		if p.raw == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, p.raw)
		if err != nil {
			return a, fmt.Errorf("store: advisor auto apply time for %q: %w", a.AppName, err)
		}
		*p.dst = t
	}
	return a, nil
}

// GetAdvisorAutoApply returns appName's state; a missing row is the zero state.
func (db *DB) GetAdvisorAutoApply(ctx context.Context, appName string) (AdvisorAutoApply, error) {
	row := db.QueryRowContext(ctx, `SELECT `+advisorAutoColumns+` FROM advisor_auto_apply WHERE app_name = ?`, appName)
	a, err := scanAdvisorAuto(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return AdvisorAutoApply{AppName: appName}, nil
	}
	if err != nil {
		return a, fmt.Errorf("store: get advisor auto apply %q: %w", appName, err)
	}
	return a, nil
}

// ListAdvisorAutoApply returns every app with state, by name.
func (db *DB) ListAdvisorAutoApply(ctx context.Context) ([]AdvisorAutoApply, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+advisorAutoColumns+` FROM advisor_auto_apply ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list advisor auto apply: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AdvisorAutoApply
	for rows.Next() {
		a, err := scanAdvisorAuto(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SaveAdvisorAutoApply stores a's change state; the opt out is never touched here.
func (db *DB) SaveAdvisorAutoApply(ctx context.Context, a AdvisorAutoApply) error {
	_, err := db.ExecContext(ctx, `INSERT INTO advisor_auto_apply (`+advisorAutoColumns+`) VALUES (?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_name) DO UPDATE SET status = excluded.status, dimension = excluded.dimension, before_value = excluded.before_value,
		after_value = excluded.after_value, applied_at = excluded.applied_at, verify_until = excluded.verify_until,
		backoff_until = excluded.backoff_until, failures = excluded.failures, message = excluded.message, attempts = excluded.attempts`,
		a.AppName, a.Status, a.Dimension, a.Before, a.After, advisorAutoTime(a.AppliedAt), advisorAutoTime(a.VerifyUntil), advisorAutoTime(a.BackoffUntil), a.Failures, a.Message, a.Attempts)
	if err != nil {
		return fmt.Errorf("store: save advisor auto apply %q: %w", a.AppName, err)
	}
	return nil
}

// SetAdvisorAutoApplyOptOut switches automatic changes off or on for one app.
func (db *DB) SetAdvisorAutoApplyOptOut(ctx context.Context, appName string, optOut bool) error {
	_, err := db.ExecContext(ctx, `INSERT INTO advisor_auto_apply (app_name, opt_out) VALUES (?, ?)
		ON CONFLICT(app_name) DO UPDATE SET opt_out = excluded.opt_out`, appName, optOut)
	if err != nil {
		return fmt.Errorf("store: set advisor auto apply opt out %q: %w", appName, err)
	}
	return nil
}
