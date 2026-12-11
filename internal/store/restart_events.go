package store

import (
	"context"
	"fmt"
	"time"
)

// RestartEvent is one observed container restart (migrations/3710_restart_events.sql).
type RestartEvent struct {
	ServiceName string
	Container   string
	At          time.Time
	// ExitCode is nil when the exit before this start was not observed.
	ExitCode  *int
	OOMKilled bool
}

// AddRestartEvent stores e once and trims the app's history to its newest keep rows.
func (db *DB) AddRestartEvent(ctx context.Context, e RestartEvent, keep int) error {
	// ref: d990f87da812
	_, err := db.ExecContext(ctx, `
		INSERT INTO restart_events (service_name, container, at, exit_code, oom_killed) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (service_name, container, at) DO NOTHING`,
		e.ServiceName, e.Container, e.At.UTC().Format(appEventTimeFormat), e.ExitCode, e.OOMKilled)
	if err != nil {
		return fmt.Errorf("store: add restart event for %q: %w", e.ServiceName, err)
	}
	_, err = db.ExecContext(ctx, `
		DELETE FROM restart_events WHERE service_name = ? AND id NOT IN (
			SELECT id FROM restart_events WHERE service_name = ? ORDER BY at DESC, id DESC LIMIT ?)`,
		e.ServiceName, e.ServiceName, max(keep, 1))
	if err != nil {
		return fmt.Errorf("store: trim restart events for %q: %w", e.ServiceName, err)
	}
	return nil
}

// ListRestartEvents returns up to limit restarts of name, newest first.
func (db *DB) ListRestartEvents(ctx context.Context, name string, limit int) ([]RestartEvent, error) {
	rows, err := db.QueryContext(ctx, `SELECT container, at, exit_code, oom_killed FROM restart_events
		WHERE service_name = ? ORDER BY at DESC, id DESC LIMIT ?`, name, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list restart events for %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []RestartEvent
	for rows.Next() {
		e := RestartEvent{ServiceName: name}
		var at string
		if err := rows.Scan(&e.Container, &at, &e.ExitCode, &e.OOMKilled); err != nil {
			return nil, fmt.Errorf("store: scan restart event: %w", err)
		}
		if e.At, err = time.Parse(appEventTimeFormat, at); err != nil {
			return nil, fmt.Errorf("store: parse restart event time: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DeleteRestartEvents drops every restart row of name.
func (db *DB) DeleteRestartEvents(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM restart_events WHERE service_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete restart events for %q: %w", name, err)
	}
	return nil
}
