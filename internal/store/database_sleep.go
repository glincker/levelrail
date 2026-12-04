package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DatabaseSleep is a managed database's sleep state. A database that never slept has the zero state.
type DatabaseSleep struct {
	Name           string
	Enabled        bool
	IdleMinutes    int
	Sleeping       bool
	Since          time.Time
	Auto           bool
	LastWakeReason string
}

// GetDatabaseSleep returns name's sleep state, zero valued when none was ever stored.
func (db *DB) GetDatabaseSleep(ctx context.Context, name string) (DatabaseSleep, error) {
	s := DatabaseSleep{Name: name}
	var since string
	err := db.QueryRowContext(ctx, `SELECT enabled, idle_minutes, sleeping, since, auto, last_wake_reason FROM database_sleep WHERE name = ?`, name).
		Scan(&s.Enabled, &s.IdleMinutes, &s.Sleeping, &since, &s.Auto, &s.LastWakeReason)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("store: get database sleep %q: %w", name, err)
	}
	if since != "" {
		if s.Since, err = time.Parse(appEventTimeFormat, since); err != nil {
			return s, fmt.Errorf("store: parse database sleep time %q: %w", name, err)
		}
	}
	return s, nil
}

// SetDatabaseSleeping sets or clears name's sleeping mark; since and auto are ignored when clearing.
func (db *DB) SetDatabaseSleeping(ctx context.Context, name string, sleeping, auto bool, since time.Time) error {
	stamp := ""
	if sleeping {
		stamp = since.UTC().Format(appEventTimeFormat)
	} else {
		auto = false
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO database_sleep (name, sleeping, since, auto) VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET sleeping = excluded.sleeping, since = excluded.since, auto = excluded.auto
	`, name, sleeping, stamp, auto); err != nil {
		return fmt.Errorf("store: set database sleeping %q: %w", name, err)
	}
	return nil
}

// SetDatabaseWakeReason records why name last woke.
func (db *DB) SetDatabaseWakeReason(ctx context.Context, name, reason string) error {
	if _, err := db.ExecContext(ctx, `UPDATE database_sleep SET last_wake_reason = ? WHERE name = ?`, reason, name); err != nil {
		return fmt.Errorf("store: set database wake reason %q: %w", name, err)
	}
	return nil
}
