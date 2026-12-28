package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DatabaseSchemaChange is one observed schema change. Changes and Deploys are JSON.
type DatabaseSchemaChange struct {
	ID      int64
	At      string
	Changes string
	Deploys string
}

// GetDatabaseSchemaState returns the last snapshot JSON and when it was read; empty when never read.
func (db *DB) GetDatabaseSchemaState(ctx context.Context, database string) (string, time.Time, error) {
	// ref: 3f73c7ce2f11
	var snapshot, checked string
	err := db.QueryRowContext(ctx, `SELECT snapshot, checked_at FROM database_schema_state WHERE database_name = ?`, database).Scan(&snapshot, &checked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("store: get schema state of %q: %w", database, err)
	}
	at, err := time.Parse(time.RFC3339, checked)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("store: parse schema state time of %q: %w", database, err)
	}
	return snapshot, at, nil
}

// SaveDatabaseSchemaState records the latest snapshot and, when change is set, the change that led to it.
func (db *DB) SaveDatabaseSchemaState(ctx context.Context, database, snapshot string, change *DatabaseSchemaChange, keep int) error {
	now := nowRFC3339()
	if _, err := db.ExecContext(ctx, `INSERT INTO database_schema_state (database_name, snapshot, checked_at) VALUES (?, ?, ?)
		ON CONFLICT(database_name) DO UPDATE SET snapshot = excluded.snapshot, checked_at = excluded.checked_at`, database, snapshot, now); err != nil {
		return fmt.Errorf("store: save schema state of %q: %w", database, err)
	}
	if change == nil {
		return nil
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO database_schema_changes (database_name, at, changes, deploys) VALUES (?, ?, ?, ?)`,
		database, now, change.Changes, change.Deploys); err != nil {
		return fmt.Errorf("store: save schema change of %q: %w", database, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM database_schema_changes WHERE database_name = ? AND id NOT IN
		(SELECT id FROM database_schema_changes WHERE database_name = ? ORDER BY id DESC LIMIT ?)`, database, database, keep); err != nil {
		return fmt.Errorf("store: trim schema changes of %q: %w", database, err)
	}
	return nil
}

// ListDatabaseSchemaChanges returns a database's changes, newest first.
func (db *DB) ListDatabaseSchemaChanges(ctx context.Context, database string, limit int) ([]DatabaseSchemaChange, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, at, changes, deploys FROM database_schema_changes WHERE database_name = ? ORDER BY id DESC LIMIT ?`, database, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list schema changes of %q: %w", database, err)
	}
	defer func() { _ = rows.Close() }()
	out := []DatabaseSchemaChange{}
	for rows.Next() {
		var c DatabaseSchemaChange
		if err := rows.Scan(&c.ID, &c.At, &c.Changes, &c.Deploys); err != nil {
			return nil, fmt.Errorf("store: scan schema change: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list schema changes of %q: %w", database, err)
	}
	return out, nil
}
