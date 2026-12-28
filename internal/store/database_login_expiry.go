package store

import (
	"context"
	"fmt"
	"time"
)

// DueDatabaseLoginExpiries lists long-lived logins past their expiry that have not been blocked yet.
func (db *DB) DueDatabaseLoginExpiries(ctx context.Context, now time.Time) ([]DatabaseAccessUser, error) {
	// ref: 1a4baad4dab6
	rows, err := db.QueryContext(ctx, `
		SELECT `+databaseAccessUserColumns+` FROM database_access_users
		WHERE kind = ? AND state = ? AND login_expired_at IS NULL AND expires_at IS NOT NULL AND expires_at <= ?
		ORDER BY expires_at
	`, DatabaseAccessKindUser, DatabaseAccessStateActive, now.UTC().Format(DatabaseAccessTimeLayout))
	if err != nil {
		return nil, fmt.Errorf("store: list due database logins: %w", err)
	}
	return collectDatabaseAccessUsers(rows)
}

// MarkDatabaseLoginExpired records that an expired login has been blocked.
func (db *DB) MarkDatabaseLoginExpired(ctx context.Context, id string, now time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE database_access_users SET login_expired_at = ? WHERE id = ?`,
		now.UTC().Format(DatabaseAccessTimeLayout), id); err != nil {
		return fmt.Errorf("store: mark database login %q expired: %w", id, err)
	}
	return nil
}
