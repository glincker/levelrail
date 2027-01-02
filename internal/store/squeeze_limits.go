package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SqueezeLimit is one app's applied reclaim limit and the limit it replaced; 0 means none.
type SqueezeLimit struct {
	AppName        string
	PreviousMemory int64
	AppliedMemory  int64
	AppliedAt      time.Time
}

const squeezeLimitSelect = `SELECT app_name, previous_memory, applied_memory, applied_at FROM squeeze_limits`

func scanSqueezeLimit(scan func(...any) error) (SqueezeLimit, error) {
	// ref: bf8fcff67307
	var l SqueezeLimit
	var at string
	if err := scan(&l.AppName, &l.PreviousMemory, &l.AppliedMemory, &at); err != nil {
		return l, err
	}
	var err error
	l.AppliedAt, err = time.Parse(time.RFC3339Nano, at)
	return l, err
}

// GetSqueezeLimit returns appName's record; ok is false when there is none.
func (db *DB) GetSqueezeLimit(ctx context.Context, appName string) (SqueezeLimit, bool, error) {
	l, err := scanSqueezeLimit(db.QueryRowContext(ctx, squeezeLimitSelect+` WHERE app_name = ?`, appName).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return SqueezeLimit{}, false, nil
	}
	if err != nil {
		return SqueezeLimit{}, false, fmt.Errorf("store: get squeeze limit for %q: %w", appName, err)
	}
	return l, true, nil
}

// ListSqueezeLimits returns every record, by app name.
func (db *DB) ListSqueezeLimits(ctx context.Context) ([]SqueezeLimit, error) {
	rows, err := db.QueryContext(ctx, squeezeLimitSelect+` ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list squeeze limits: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SqueezeLimit
	for rows.Next() {
		l, err := scanSqueezeLimit(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan squeeze limit: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SaveSqueezeLimit inserts or replaces l.
func (db *DB) SaveSqueezeLimit(ctx context.Context, l SqueezeLimit) error {
	_, err := db.ExecContext(ctx, `INSERT INTO squeeze_limits (app_name, previous_memory, applied_memory, applied_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (app_name) DO UPDATE SET previous_memory = excluded.previous_memory,
		applied_memory = excluded.applied_memory, applied_at = excluded.applied_at`,
		l.AppName, l.PreviousMemory, l.AppliedMemory, l.AppliedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: save squeeze limit for %q: %w", l.AppName, err)
	}
	return nil
}

// DeleteSqueezeLimit drops appName's record.
func (db *DB) DeleteSqueezeLimit(ctx context.Context, appName string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM squeeze_limits WHERE app_name = ?`, appName); err != nil {
		return fmt.Errorf("store: delete squeeze limit for %q: %w", appName, err)
	}
	return nil
}
