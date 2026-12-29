package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// SetDeployNote writes the note of one deploy attempt (migrations/4535); an empty note removes it.
func (db *DB) SetDeployNote(ctx context.Context, serviceName, attemptID, note, by string) error {
	// ref: 8d553ddf64f0
	var err error
	if note == "" {
		_, err = db.ExecContext(ctx, `DELETE FROM deploy_notes WHERE deploy_attempt_id = ?`, attemptID)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO deploy_notes (deploy_attempt_id, service_name, note, updated_by, updated_at)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (deploy_attempt_id) DO UPDATE SET
			note = excluded.note, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
			attemptID, serviceName, note, by, time.Now().UTC().Format(time.RFC3339Nano))
	}
	if err != nil {
		return fmt.Errorf("store: set deploy note %q: %w", attemptID, err)
	}
	return nil
}

// DeployNotes returns the notes of the given attempt ids; ids without a note are absent.
func (db *DB) DeployNotes(ctx context.Context, attemptIDs []string) (map[string]string, error) {
	ids, err := json.Marshal(attemptIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode deploy note ids: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `SELECT deploy_attempt_id, note FROM deploy_notes
		WHERE deploy_attempt_id IN (SELECT value FROM json_each(?))`, string(ids))
	if err != nil {
		return nil, fmt.Errorf("store: list deploy notes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, note string
		if err := rows.Scan(&id, &note); err != nil {
			return nil, fmt.Errorf("store: scan deploy note: %w", err)
		}
		out[id] = note
	}
	return out, rows.Err()
}
