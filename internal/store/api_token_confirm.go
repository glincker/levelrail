package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SetAPITokenConfirm sets whether a token requires a person to confirm destructive agent actions.
func (db *DB) SetAPITokenConfirm(ctx context.Context, tokenID string, required bool) error {
	// ref: 884a92132272
	if !required {
		if _, err := db.ExecContext(ctx, `DELETE FROM api_token_confirm WHERE token_id = ?`, tokenID); err != nil {
			return fmt.Errorf("store: clear token confirm: %w", err)
		}
		return nil
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO api_token_confirm (token_id, updated_at) VALUES (?, ?)
		ON CONFLICT(token_id) DO UPDATE SET updated_at = excluded.updated_at`,
		tokenID, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: set token confirm: %w", err)
	}
	return nil
}

// GetAPITokenConfirm reports whether the token requires confirmation.
func (db *DB) GetAPITokenConfirm(ctx context.Context, tokenID string) (bool, error) {
	var one int
	err := db.reader().QueryRowContext(ctx, `SELECT 1 FROM api_token_confirm WHERE token_id = ?`, tokenID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: get token confirm: %w", err)
	}
	return true, nil
}

// ListAPITokenConfirm returns the ids of tokens that require confirmation.
func (db *DB) ListAPITokenConfirm(ctx context.Context) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT token_id FROM api_token_confirm`)
	if err != nil {
		return nil, fmt.Errorf("store: list token confirm: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: list token confirm: %w", err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list token confirm: %w", err)
	}
	return out, nil
}
