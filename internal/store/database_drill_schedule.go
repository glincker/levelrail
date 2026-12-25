package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DatabaseDrillSchedule is one database's restore drill cadence; EveryHours 0 means drills are off.
type DatabaseDrillSchedule struct {
	DatabaseName string
	EveryHours   int
	UpdatedAt    string
}

// GetDatabaseDrillSchedule returns the saved cadence, or ok false when the database inherits the global interval.
func (db *DB) GetDatabaseDrillSchedule(ctx context.Context, name string) (DatabaseDrillSchedule, bool, error) {
	// ref: f46f2bf31b48
	var s DatabaseDrillSchedule
	err := db.QueryRowContext(ctx, `SELECT database_name, every_hours, updated_at FROM database_drill_schedules WHERE database_name = ?`, name).
		Scan(&s.DatabaseName, &s.EveryHours, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseDrillSchedule{}, false, nil
	}
	if err != nil {
		return DatabaseDrillSchedule{}, false, fmt.Errorf("store: get drill schedule for %q: %w", name, err)
	}
	return s, true, nil
}

// SetDatabaseDrillSchedule saves the cadence for one database.
func (db *DB) SetDatabaseDrillSchedule(ctx context.Context, name string, everyHours int, at time.Time) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO database_drill_schedules (database_name, every_hours, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(database_name) DO UPDATE SET every_hours = excluded.every_hours, updated_at = excluded.updated_at
	`, name, everyHours, at.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: set drill schedule for %q: %w", name, err)
	}
	return nil
}

// ClearDatabaseDrillSchedule returns a database to the global interval.
func (db *DB) ClearDatabaseDrillSchedule(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM database_drill_schedules WHERE database_name = ?`, name); err != nil {
		return fmt.Errorf("store: clear drill schedule for %q: %w", name, err)
	}
	return nil
}

// TrimDatabaseDrills keeps the newest keep finished drills of each database and drops the rest.
// Canceled drills are capped on their own and a running one is not counted, so neither pushes a result out.
func (db *DB) TrimDatabaseDrills(ctx context.Context, keep int) (int64, error) {
	if keep <= 0 {
		return 0, nil
	}
	res, err := db.ExecContext(ctx, `
		DELETE FROM backup_drills
		WHERE database_name != '' AND status != ? AND id NOT IN (
			SELECT id FROM (
				SELECT id, ROW_NUMBER() OVER (PARTITION BY database_name, `+runCanceled+` ORDER BY started_at DESC) AS rn
				FROM backup_drills WHERE database_name != '' AND status != ?
			) WHERE rn <= ?
		)
	`, DrillStatusRunning, DrillStatusRunning, keep)
	if err != nil {
		return 0, fmt.Errorf("store: trim database drills: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
