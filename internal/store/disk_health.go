package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DiskReading is one SMART snapshot of a disk. A nil field was not reported.
type DiskReading struct {
	NodeID, Disk string
	At           time.Time
	Passed       *bool
	Reallocated  *int64
	Pending      *int64
	MediaErrors  *int64
	PercentUsed  *int64
	Celsius      *int64
}

// diskTimeLayout is fixed width, so stored text sorts by time.
const diskTimeLayout = "2006-01-02T15:04:05Z"

// AddDiskReading stores one snapshot.
func (db *DB) AddDiskReading(ctx context.Context, r DiskReading) error {
	// ref: e28095ee22d8
	_, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO disk_health_readings
(node_id, disk, at, passed, reallocated, pending, media_errors, percent_used, celsius) VALUES (?,?,?,?,?,?,?,?,?)`,
		r.NodeID, r.Disk, r.At.UTC().Format(diskTimeLayout), r.Passed, r.Reallocated, r.Pending, r.MediaErrors, r.PercentUsed, r.Celsius)
	if err != nil {
		return fmt.Errorf("store: add disk reading: %w", err)
	}
	return nil
}

// ListDiskReadings returns a server's snapshots since since, by disk then oldest first.
func (db *DB) ListDiskReadings(ctx context.Context, nodeID string, since time.Time) ([]DiskReading, error) {
	rows, err := db.QueryContext(ctx, `SELECT disk, at, passed, reallocated, pending, media_errors, percent_used, celsius
FROM disk_health_readings WHERE node_id = ? AND at >= ? ORDER BY disk, at`, nodeID, since.UTC().Format(diskTimeLayout))
	if err != nil {
		return nil, fmt.Errorf("store: list disk readings: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	var out []DiskReading
	for rows.Next() {
		r := DiskReading{NodeID: nodeID}
		var at string
		if err := rows.Scan(&r.Disk, &at, &r.Passed, &r.Reallocated, &r.Pending, &r.MediaErrors, &r.PercentUsed, &r.Celsius); err != nil {
			return nil, fmt.Errorf("store: scan disk reading: %w", err)
		}
		if r.At, err = time.Parse(diskTimeLayout, at); err != nil {
			return nil, fmt.Errorf("store: disk reading time: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PruneDiskReadings drops snapshots older than before.
func (db *DB) PruneDiskReadings(ctx context.Context, before time.Time) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM disk_health_readings WHERE at < ?`, before.UTC().Format(diskTimeLayout)); err != nil {
		return fmt.Errorf("store: prune disk readings: %w", err)
	}
	return nil
}

// LastDiskSelfTest is when a test of this kind was last started, zero if never.
func (db *DB) LastDiskSelfTest(ctx context.Context, nodeID, disk, kind string) (time.Time, error) {
	var at string
	err := db.QueryRowContext(ctx, `SELECT started_at FROM disk_selftests WHERE node_id = ? AND disk = ? AND kind = ?`, nodeID, disk, kind).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("store: last disk self test: %w", err)
	}
	t, err := time.Parse(diskTimeLayout, at)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: disk self test time: %w", err)
	}
	return t, nil
}

// SetDiskSelfTest records that a test was started.
func (db *DB) SetDiskSelfTest(ctx context.Context, nodeID, disk, kind string, at time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO disk_selftests (node_id, disk, kind, started_at) VALUES (?,?,?,?)
ON CONFLICT(node_id, disk, kind) DO UPDATE SET started_at = excluded.started_at`, nodeID, disk, kind, at.UTC().Format(diskTimeLayout))
	if err != nil {
		return fmt.Errorf("store: set disk self test: %w", err)
	}
	return nil
}
