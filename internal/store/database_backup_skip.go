package store

import (
	"context"
	"fmt"
	"time"
)

// SetDatabaseBackupSkip records why a scheduled backup was not attempted; an empty reason clears it.
func (db *DB) SetDatabaseBackupSkip(ctx context.Context, name, reason string, at time.Time) error {
	// ref: fe3bfe52d898
	stamp := ""
	if reason != "" {
		stamp = at.UTC().Format(time.RFC3339)
	}
	if _, err := db.ExecContext(ctx, `UPDATE desired_databases SET backup_skipped_at = ?, backup_skip_reason = ? WHERE name = ?`, stamp, reason, name); err != nil {
		return fmt.Errorf("store: set backup skip for database %q: %w", name, err)
	}
	return nil
}
