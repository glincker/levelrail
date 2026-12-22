package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// NASHealthSample is one scheduled poll of a NAS.
type NASHealthSample struct {
	Host                 string
	CheckedAt            string
	Reachable            bool
	Status               string
	Problems             []string
	MaxDiskTempC         int
	MaxVolumeUsedPercent int
}

// NASHealthState is the last alerted problem set and the change waiting to be confirmed.
type NASHealthState struct {
	Alerted      string
	Pending      string
	PendingCount int
}

// AddNASHealthSample stores a poll; a host deleted meanwhile is ignored.
func (db *DB) AddNASHealthSample(ctx context.Context, s NASHealthSample) error {
	// ref: 3549f5f9427b
	problems, err := json.Marshal(s.Problems)
	if err != nil {
		return fmt.Errorf("store: encode nas problems: %w", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO nas_health_history
		(host, checked_at, reachable, status, problems, max_disk_temp_c, max_volume_used_percent)
		SELECT ?,?,?,?,?,?,? WHERE EXISTS (SELECT 1 FROM nas_snmp_hosts WHERE host = ?)`,
		s.Host, s.CheckedAt, s.Reachable, s.Status, string(problems), s.MaxDiskTempC, s.MaxVolumeUsedPercent, s.Host)
	if err != nil {
		return fmt.Errorf("store: add nas health sample: %w", err)
	}
	return nil
}

// ListNASHealthSamples returns a host's polls, newest first.
func (db *DB) ListNASHealthSamples(ctx context.Context, host string, limit int) ([]NASHealthSample, error) {
	rows, err := db.QueryContext(ctx, `SELECT host, checked_at, reachable, status, problems, max_disk_temp_c, max_volume_used_percent
		FROM nas_health_history WHERE host = ? ORDER BY checked_at DESC LIMIT ?`, host, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list nas health samples: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []NASHealthSample{}
	for rows.Next() {
		var s NASHealthSample
		var problems string
		if err := rows.Scan(&s.Host, &s.CheckedAt, &s.Reachable, &s.Status, &problems, &s.MaxDiskTempC, &s.MaxVolumeUsedPercent); err != nil {
			return nil, fmt.Errorf("store: scan nas health sample: %w", err)
		}
		if err := json.Unmarshal([]byte(problems), &s.Problems); err != nil {
			return nil, fmt.Errorf("store: decode nas problems: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list nas health samples: %w", err)
	}
	return out, nil
}

// PruneNASHealthSamples removes polls checked before the given RFC3339 time.
func (db *DB) PruneNASHealthSamples(ctx context.Context, before string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM nas_health_history WHERE checked_at < ?`, before); err != nil {
		return fmt.Errorf("store: prune nas health samples: %w", err)
	}
	return nil
}

// GetNASHealthState returns the zero state for a host never alerted on.
func (db *DB) GetNASHealthState(ctx context.Context, host string) (NASHealthState, error) {
	var s NASHealthState
	err := db.QueryRowContext(ctx, `SELECT alerted, pending, pending_count FROM nas_health_state WHERE host = ?`, host).
		Scan(&s.Alerted, &s.Pending, &s.PendingCount)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return NASHealthState{}, fmt.Errorf("store: get nas health state: %w", err)
	}
	return s, nil
}

// SaveNASHealthState upserts a host's alert state.
func (db *DB) SaveNASHealthState(ctx context.Context, host string, s NASHealthState) error {
	_, err := db.ExecContext(ctx, `INSERT INTO nas_health_state (host, alerted, pending, pending_count) VALUES (?,?,?,?)
		ON CONFLICT(host) DO UPDATE SET alerted=excluded.alerted, pending=excluded.pending, pending_count=excluded.pending_count`,
		host, s.Alerted, s.Pending, s.PendingCount)
	if err != nil {
		return fmt.Errorf("store: save nas health state: %w", err)
	}
	return nil
}
