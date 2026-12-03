package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// CommitSigning is an app's signed-commit policy. The zero value means off.
type CommitSigning struct {
	AppName     string
	Required    bool
	AllowedKeys []string
	UpdatedAt   time.Time
}

// GetCommitSigning returns the policy for name, or the zero policy when none was saved.
func (db *DB) GetCommitSigning(ctx context.Context, name string) (CommitSigning, error) {
	var keysJSON, updated string
	var required int
	err := db.QueryRowContext(ctx, `SELECT required, allowed_keys, updated_at FROM app_commit_signing WHERE app_name = ?`, name).
		Scan(&required, &keysJSON, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return CommitSigning{AppName: name}, nil
	}
	if err != nil {
		return CommitSigning{}, fmt.Errorf("store: get commit signing %q: %w", name, err)
	}
	out := CommitSigning{AppName: name, Required: required != 0}
	if err := json.Unmarshal([]byte(keysJSON), &out.AllowedKeys); err != nil {
		return CommitSigning{}, fmt.Errorf("store: decode commit signing keys for %q: %w", name, err)
	}
	out.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return out, nil
}

// SaveCommitSigning upserts s. The app must exist (foreign key).
func (db *DB) SaveCommitSigning(ctx context.Context, s CommitSigning) error {
	keys := s.AllowedKeys
	if keys == nil {
		keys = []string{}
	}
	b, err := json.Marshal(keys)
	if err != nil {
		return fmt.Errorf("store: encode commit signing keys for %q: %w", s.AppName, err)
	}
	required := 0
	if s.Required {
		required = 1
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO app_commit_signing (app_name, required, allowed_keys, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (app_name) DO UPDATE SET required = excluded.required, allowed_keys = excluded.allowed_keys, updated_at = excluded.updated_at
	`, s.AppName, required, string(b), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: save commit signing %q: %w", s.AppName, err)
	}
	return nil
}
