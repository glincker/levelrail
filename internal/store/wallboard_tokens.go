package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrWallboardTokenNotFound is returned for an unknown or revoked wall board link.
var ErrWallboardTokenNotFound = errors.New("store: wall board link not found")

// WallboardToken is one read-only board link; only the token's hash is stored.
type WallboardToken struct {
	ID, Name, TokenHash, CreatedAt, ExpiresAt string
}

// SaveWallboardToken stores a new link.
func (db *DB) SaveWallboardToken(ctx context.Context, t WallboardToken) error {
	// ref: 4b33f857a3ff
	if _, err := db.ExecContext(ctx, `INSERT INTO wallboard_tokens (id, name, token_hash, created_at, expires_at) VALUES (?,?,?,?,?)`,
		t.ID, t.Name, t.TokenHash, t.CreatedAt, t.ExpiresAt); err != nil {
		return fmt.Errorf("store: save wall board link: %w", err)
	}
	return nil
}

// ListWallboardTokens returns every link, newest first.
func (db *DB) ListWallboardTokens(ctx context.Context) ([]WallboardToken, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, token_hash, created_at, expires_at FROM wallboard_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list wall board links: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	var out []WallboardToken
	for rows.Next() {
		var t WallboardToken
		if err := rows.Scan(&t.ID, &t.Name, &t.TokenHash, &t.CreatedAt, &t.ExpiresAt); err != nil {
			return nil, fmt.Errorf("store: scan wall board link: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetWallboardTokenByHash resolves a presented token.
func (db *DB) GetWallboardTokenByHash(ctx context.Context, hash string) (WallboardToken, error) {
	var t WallboardToken
	err := db.QueryRowContext(ctx, `SELECT id, name, token_hash, created_at, expires_at FROM wallboard_tokens WHERE token_hash = ?`, hash).
		Scan(&t.ID, &t.Name, &t.TokenHash, &t.CreatedAt, &t.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrWallboardTokenNotFound
	}
	if err != nil {
		return t, fmt.Errorf("store: get wall board link: %w", err)
	}
	return t, nil
}

// DeleteWallboardToken revokes a link.
func (db *DB) DeleteWallboardToken(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM wallboard_tokens WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete wall board link: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrWallboardTokenNotFound
	}
	return nil
}
