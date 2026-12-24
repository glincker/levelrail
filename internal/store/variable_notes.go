package store

import (
	"context"
	"fmt"
	"time"
)

// ListVariableNotes returns an app's notes keyed by variable name.
func (db *DB) ListVariableNotes(ctx context.Context, app string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT key, note FROM app_variable_notes WHERE app_name = ?`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list variable notes for %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var key, note string
		if err := rows.Scan(&key, &note); err != nil {
			return nil, fmt.Errorf("store: scan variable note: %w", err)
		}
		out[key] = note
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list variable notes for %q: %w", app, err)
	}
	return out, nil
}

// SaveVariableNote sets the note on one variable; an empty note removes it.
func (db *DB) SaveVariableNote(ctx context.Context, app, key, note string) error {
	var err error
	if note == "" {
		_, err = db.ExecContext(ctx, `DELETE FROM app_variable_notes WHERE app_name = ? AND key = ?`, app, key)
	} else {
		_, err = db.ExecContext(ctx, `
			INSERT INTO app_variable_notes (app_name, key, note, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (app_name, key) DO UPDATE SET note = excluded.note, updated_at = excluded.updated_at
		`, app, key, note, time.Now().UTC().Format(time.RFC3339Nano))
	}
	if err != nil {
		return fmt.Errorf("store: save variable note for %q: %w", app, err)
	}
	return nil
}

// CopyVariableNotes carries one app's notes onto another, keeping notes the target already has.
func (db *DB) CopyVariableNotes(ctx context.Context, from, to string) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO app_variable_notes (app_name, key, note, updated_at)
		SELECT ?, key, note, updated_at FROM app_variable_notes WHERE app_name = ?
		ON CONFLICT (app_name, key) DO NOTHING
	`, to, from)
	if err != nil {
		return fmt.Errorf("store: copy variable notes from %q to %q: %w", from, to, err)
	}
	return nil
}
