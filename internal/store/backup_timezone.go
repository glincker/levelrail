package store

import (
	"context"
	"fmt"
)

// SetDatabaseBackupTimezone sets the zone name's backup cron is read in; "" is UTC.
func (db *DB) SetDatabaseBackupTimezone(ctx context.Context, name, zone string) error {
	// ref: 8237581ffe37
	res, err := db.ExecContext(ctx, `UPDATE desired_databases SET backup_timezone = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, zone, name)
	if err != nil {
		return fmt.Errorf("store: set backup time zone for database %q: %w", name, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: set backup time zone for database %q: rows affected: %w", name, err)
	} else if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}
