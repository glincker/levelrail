package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DatabaseAsk is the per-database opt in to asking questions in plain language.
type DatabaseAsk struct {
	DatabaseName string
	Enabled      bool
	UpdatedBy    string
	UpdatedAt    time.Time
}

// GetDatabaseAsk returns a database's opt in; a database with no row is off.
func (db *DB) GetDatabaseAsk(ctx context.Context, name string) (DatabaseAsk, error) {
	out := DatabaseAsk{DatabaseName: name}
	var updatedAt string
	err := db.QueryRowContext(ctx,
		`SELECT enabled, updated_by, updated_at FROM database_ask WHERE database_name = ?`, name).
		Scan(&out.Enabled, &out.UpdatedBy, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return DatabaseAsk{DatabaseName: name}, fmt.Errorf("store: get database ask %s: %w", name, err)
	}
	if t, perr := time.Parse(time.RFC3339Nano, updatedAt); perr == nil {
		out.UpdatedAt = t
	}
	return out, nil
}

// SetDatabaseAsk stores a managed database's opt in; an unknown name is ErrDatabaseNotFound.
func (db *DB) SetDatabaseAsk(ctx context.Context, a DatabaseAsk) error {
	res, err := db.ExecContext(ctx, `
		INSERT INTO database_ask (database_name, enabled, updated_by, updated_at)
		SELECT name, ?, ?, ? FROM desired_databases WHERE name = ?
		ON CONFLICT(database_name) DO UPDATE SET
			enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		a.Enabled, a.UpdatedBy, FormatAuditTime(a.UpdatedAt), a.DatabaseName)
	if err != nil {
		return fmt.Errorf("store: set database ask %s: %w", a.DatabaseName, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set database ask %s: %w", a.DatabaseName, err)
	}
	if n == 0 {
		return ErrDatabaseNotFound
	}
	return nil
}
