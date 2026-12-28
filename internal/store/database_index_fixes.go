package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Index fix states.
const (
	IndexFixRunning   = "running"
	IndexFixSucceeded = "succeeded"
	IndexFixFailed    = "failed"
	IndexFixUndone    = "undone"
)

// ErrIndexFixNotFound means no such index change.
var ErrIndexFixNotFound = errors.New("store: index change not found")

// ErrIndexFixBusy means another index change is running on the database.
var ErrIndexFixBusy = errors.New("store: an index change is already running on this database")

// IndexFix is one index added or dropped from the advisor.
type IndexFix struct {
	ID, Database, Schema, Table, Index string
	Action, Definition, State, Error   string
	RequestedBy                        string
	CreatedAt                          time.Time
}

// SaveIndexFix inserts a change or updates its state. A second running change on a database is ErrIndexFixBusy.
func (db *DB) SaveIndexFix(ctx context.Context, f IndexFix) error {
	// ref: a2677b10678c
	_, err := db.ExecContext(ctx, `INSERT INTO database_index_fixes
		(id, database_name, schema_name, table_name, index_name, action, definition, state, error, requested_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET state = excluded.state, error = excluded.error`,
		f.ID, f.Database, f.Schema, f.Table, f.Index, f.Action, f.Definition, f.State, f.Error, f.RequestedBy, f.CreatedAt.UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrIndexFixBusy
	}
	if err != nil {
		return fmt.Errorf("store: save index change on %q: %w", f.Database, err)
	}
	return nil
}

const selectIndexFix = `SELECT id, database_name, schema_name, table_name, index_name, action, definition, state, error, requested_by, created_at FROM database_index_fixes`

func scanIndexFix(scan func(...any) error) (IndexFix, error) {
	var f IndexFix
	var created string
	if err := scan(&f.ID, &f.Database, &f.Schema, &f.Table, &f.Index, &f.Action, &f.Definition, &f.State, &f.Error, &f.RequestedBy, &created); err != nil {
		return f, err
	}
	f.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return f, nil
}

// GetIndexFix reads one change of a database.
func (db *DB) GetIndexFix(ctx context.Context, database, id string) (IndexFix, error) {
	f, err := scanIndexFix(db.QueryRowContext(ctx, selectIndexFix+` WHERE database_name = ? AND id = ?`, database, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrIndexFixNotFound
	}
	if err != nil {
		return f, fmt.Errorf("store: get index change %q: %w", id, err)
	}
	return f, nil
}

// ListIndexFixes returns a database's changes, newest first.
func (db *DB) ListIndexFixes(ctx context.Context, database string, limit int) ([]IndexFix, error) {
	rows, err := db.QueryContext(ctx, selectIndexFix+` WHERE database_name = ? ORDER BY created_at DESC, id DESC LIMIT ?`, database, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list index changes of %q: %w", database, err)
	}
	defer func() { _ = rows.Close() }()
	out := []IndexFix{}
	for rows.Next() {
		f, err := scanIndexFix(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan index change of %q: %w", database, err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list index changes of %q: %w", database, err)
	}
	return out, nil
}
