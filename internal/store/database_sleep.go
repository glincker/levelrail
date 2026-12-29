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
	// ref: f6063441f655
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

// ListSleepingDatabases returns the names marked asleep. A mark only counts while the database is suspended.
func (db *DB) ListSleepingDatabases(ctx context.Context) (map[string]bool, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT name FROM database_sleep WHERE sleeping = 1`)
	if err != nil {
		return nil, fmt.Errorf("store: list sleeping databases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan sleeping database: %w", err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list sleeping databases: %w", err)
	}
	return out, nil
}

// SleepDatabase stops a running database and marks it asleep in one transaction. It reports
// false, changing nothing, when the database is already suspended or gone.
func (db *DB) SleepDatabase(ctx context.Context, name string, auto bool, since time.Time) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("store: sleep database %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE desired_databases SET suspended = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ? AND suspended = 0
	`, name)
	if err != nil {
		return false, fmt.Errorf("store: sleep database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: sleep database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO database_sleep (name, sleeping, since, auto) VALUES (?, 1, ?, ?)
		ON CONFLICT(name) DO UPDATE SET sleeping = 1, since = excluded.since, auto = excluded.auto
	`, name, since.UTC().Format(appEventTimeFormat), auto); err != nil {
		return false, fmt.Errorf("store: mark database %q asleep: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("store: sleep database %q: commit: %w", name, err)
	}
	return true, nil
}

// WakeDatabase starts a sleeping database and clears its mark in one transaction. It reports
// false, changing nothing, when the database is not asleep, so a plain stop is never undone.
// ErrDatabaseUpgradeActive means an upgrade owns the data volume.
func (db *DB) WakeDatabase(ctx context.Context, name string) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("store: wake database %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE desired_databases SET suspended = 0, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ? AND suspended = 1 AND EXISTS (SELECT 1 FROM database_sleep s WHERE s.name = desired_databases.name AND s.sleeping = 1)
		  AND NOT `+databaseUpgradeOpen, name, name, name)
	if err != nil {
		return false, fmt.Errorf("store: wake database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: wake database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		var upgrading bool
		if err := tx.QueryRowContext(ctx, `SELECT `+databaseUpgradeOpen, name, name).Scan(&upgrading); err != nil {
			return false, fmt.Errorf("store: wake database %q: check upgrades: %w", name, err)
		}
		if upgrading {
			return false, ErrDatabaseUpgradeActive
		}
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE database_sleep SET sleeping = 0, since = '', auto = 0 WHERE name = ?`, name); err != nil {
		return false, fmt.Errorf("store: clear sleep mark of database %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("store: wake database %q: commit: %w", name, err)
	}
	return true, nil
}

// SetDatabaseWakeReason records why name last woke.
func (db *DB) SetDatabaseWakeReason(ctx context.Context, name, reason string) error {
	if _, err := db.ExecContext(ctx, `UPDATE database_sleep SET last_wake_reason = ? WHERE name = ?`, reason, name); err != nil {
		return fmt.Errorf("store: set database wake reason %q: %w", name, err)
	}
	return nil
}
