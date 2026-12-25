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

// dropVariableNotes removes the notes of deleted keys, in the transaction that wrote the new env. A key
// that still has another home, as when it becomes a secret or a vault reference, keeps its note.
func dropVariableNotes(ctx context.Context, e execer, app string, keys ...string) error {
	for _, key := range keys {
		if _, err := e.ExecContext(ctx, `
			DELETE FROM app_variable_notes WHERE app_name = ?1 AND key = ?2 AND NOT EXISTS (
				SELECT 1 FROM desired_services AS s WHERE s.name = ?1 AND (
					EXISTS (SELECT 1 FROM json_each(COALESCE(NULLIF(s.env, ''), '{}')) AS j WHERE j.key = ?2)
					OR EXISTS (SELECT 1 FROM json_each(COALESCE(NULLIF(s.vault_env, ''), '{}')) AS j WHERE j.key = ?2)
					OR EXISTS (SELECT 1 FROM json_each(COALESCE(NULLIF(s.database_env, ''), '{}')) AS j WHERE j.key = ?2)
					OR EXISTS (SELECT 1 FROM json_each(COALESCE(NULLIF(s.secret_env, ''), '[]')) AS j
						WHERE CASE j.type WHEN 'object' THEN json_extract(j.value, '$.name') ELSE j.value END = ?2)))
			AND NOT EXISTS (SELECT 1 FROM service_secret_values WHERE service_name = ?1 AND env_key = ?2)`, app, key); err != nil {
			return fmt.Errorf("store: drop variable notes of %q: %w", app, err)
		}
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
