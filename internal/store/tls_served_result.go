package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SaveTLSServedResult replaces the stored served certificate check result.
func (db *DB) SaveTLSServedResult(ctx context.Context, result []byte) error {
	// ref: b5bcc9894fd1
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tls_served_result (id, result) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET result = excluded.result
	`, string(result)); err != nil {
		return fmt.Errorf("store: save tls served result: %w", err)
	}
	return nil
}

// GetTLSServedResult returns the stored result, nil when no check has run.
func (db *DB) GetTLSServedResult(ctx context.Context) ([]byte, error) {
	var result string
	err := db.QueryRowContext(ctx, `SELECT result FROM tls_served_result WHERE id = 1`).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get tls served result: %w", err)
	}
	return []byte(result), nil
}
