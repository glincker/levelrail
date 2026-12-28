package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrOutageNotFound is returned for an unknown outage id.
var ErrOutageNotFound = errors.New("store: outage not found")

// OutageState is the last sign of life, used to size the next gap.
type OutageState struct {
	HeartbeatAt, UplinkDown, Running string
	BootTime                         int64
}

// Outage is one period the server or its uplink was gone.
type Outage struct {
	ID, Kind, StartedAt, EndedAt, RunningBefore string
}

// GetOutageState returns false before the first heartbeat.
func (db *DB) GetOutageState(ctx context.Context) (OutageState, bool, error) {
	// ref: 25ff2b7eb244
	var s OutageState
	err := db.QueryRowContext(ctx, `SELECT heartbeat_at, boot_time, uplink_down, running FROM outage_state WHERE id = 1`).
		Scan(&s.HeartbeatAt, &s.BootTime, &s.UplinkDown, &s.Running)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, nil
	}
	if err != nil {
		return s, false, fmt.Errorf("store: get outage state: %w", err)
	}
	return s, true, nil
}

// SaveOutageState replaces the heartbeat row.
func (db *DB) SaveOutageState(ctx context.Context, s OutageState) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO outage_state (id, heartbeat_at, boot_time, uplink_down, running) VALUES (1,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET heartbeat_at = excluded.heartbeat_at, boot_time = excluded.boot_time, uplink_down = excluded.uplink_down, running = excluded.running`,
		s.HeartbeatAt, s.BootTime, s.UplinkDown, s.Running); err != nil {
		return fmt.Errorf("store: save outage state: %w", err)
	}
	return nil
}

// SaveOutage records an outage and keeps the newest keep rows.
func (db *DB) SaveOutage(ctx context.Context, o Outage, keep int) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO outages (id, kind, started_at, ended_at, running_before) VALUES (?,?,?,?,?)`,
		o.ID, o.Kind, o.StartedAt, o.EndedAt, o.RunningBefore); err != nil {
		return fmt.Errorf("store: save outage: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM outages WHERE id NOT IN (SELECT id FROM outages ORDER BY ended_at DESC LIMIT ?)`, keep); err != nil {
		return fmt.Errorf("store: trim outages: %w", err)
	}
	return nil
}

// ListOutages returns the newest first.
func (db *DB) ListOutages(ctx context.Context) ([]Outage, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, kind, started_at, ended_at, running_before FROM outages ORDER BY ended_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list outages: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	var out []Outage
	for rows.Next() {
		var o Outage
		if err := rows.Scan(&o.ID, &o.Kind, &o.StartedAt, &o.EndedAt, &o.RunningBefore); err != nil {
			return nil, fmt.Errorf("store: scan outage: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
