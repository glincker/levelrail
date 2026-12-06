package store

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/monitor"
)

var _ monitor.LocationStore = (*DB)(nil)

// InsertLocationResults stores one probe round across locations.
func (db *DB) InsertLocationResults(ctx context.Context, rows []monitor.LocationResult) error {
	// ref: f8493e56ba4f
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: insert monitor location results: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO monitor_location_results (monitor_id, at, location, status, latency_ms, code, reason)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			r.MonitorID, r.At, r.Location, r.Status, r.LatencyMS, r.Code, r.Reason); err != nil {
			return fmt.Errorf("store: insert monitor location result: %w", err)
		}
	}
	return tx.Commit()
}

// ListLocationResults returns a monitor's per location outcomes since a time, newest first.
func (db *DB) ListLocationResults(ctx context.Context, id string, since int64, limit int) ([]monitor.LocationResult, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT monitor_id, at, location, status, latency_ms, code, reason FROM monitor_location_results
		WHERE monitor_id = ? AND at >= ? ORDER BY at DESC, location LIMIT ?`, id, since, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list monitor location results: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []monitor.LocationResult
	for rows.Next() {
		var r monitor.LocationResult
		if err := rows.Scan(&r.MonitorID, &r.At, &r.Location, &r.Status, &r.LatencyMS, &r.Code, &r.Reason); err != nil {
			return nil, fmt.Errorf("store: scan monitor location result: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate monitor location results: %w", err)
	}
	return out, nil
}

// PruneLocationResults deletes up to limit outcomes older than before.
func (db *DB) PruneLocationResults(ctx context.Context, id string, before int64, limit int) (int, error) {
	res, err := db.ExecContext(ctx, `
		DELETE FROM monitor_location_results WHERE monitor_id = ? AND (at, location) IN
		(SELECT at, location FROM monitor_location_results WHERE monitor_id = ? AND at < ? LIMIT ?)`, id, id, before, limit)
	if err != nil {
		return 0, fmt.Errorf("store: prune monitor location results: %w", err)
	}
	n, err := res.RowsAffected()
	return int(n), err
}
