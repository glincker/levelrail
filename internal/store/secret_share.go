package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrSecretShareNotFound covers an unknown, used, revoked and expired share alike,
// so a caller cannot tell the cases apart.
var ErrSecretShareNotFound = errors.New("store: secret share not found")

// SecretShare is one pending one-time share. Source is a label such as "app/KEY"
// or "text", never a value.
type SecretShare struct {
	ID         string
	TokenHash  string
	Ciphertext []byte
	OwnerType  string
	OwnerID    string
	Source     string
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

// CreateSecretShare stores a new share.
func (db *DB) CreateSecretShare(ctx context.Context, s SecretShare) error {
	// ref: 17b01a62e8e0
	_, err := db.ExecContext(ctx, `
		INSERT INTO secret_shares (id, token_hash, ciphertext, owner_type, owner_id, source, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, s.ID, s.TokenHash, s.Ciphertext, s.OwnerType, s.OwnerID, s.Source,
		s.CreatedAt.UnixNano(), s.ExpiresAt.UnixNano())
	if err != nil {
		return fmt.Errorf("store: create secret share: %w", err)
	}
	return nil
}

// ConsumeSecretShare deletes the share behind tokenHash and returns it. The single
// DELETE ... RETURNING statement is atomic, so of two concurrent reads only one gets a row.
func (db *DB) ConsumeSecretShare(ctx context.Context, tokenHash string, now time.Time) (SecretShare, error) {
	var s SecretShare
	var created, expires int64
	err := db.QueryRowContext(ctx, `
		DELETE FROM secret_shares WHERE token_hash = ? AND expires_at > ?
		RETURNING id, ciphertext, owner_type, owner_id, source, created_at, expires_at
	`, tokenHash, now.UnixNano()).Scan(&s.ID, &s.Ciphertext, &s.OwnerType, &s.OwnerID, &s.Source, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return SecretShare{}, ErrSecretShareNotFound
	}
	if err != nil {
		return SecretShare{}, fmt.Errorf("store: consume secret share: %w", err)
	}
	s.CreatedAt = time.Unix(0, created).UTC()
	s.ExpiresAt = time.Unix(0, expires).UTC()
	return s, nil
}

// PeekSecretShare reports the expiry of a live share without consuming it, so link
// previews can look at a link without burning it.
func (db *DB) PeekSecretShare(ctx context.Context, tokenHash string, now time.Time) (time.Time, error) {
	var expires int64
	err := db.QueryRowContext(ctx, `SELECT expires_at FROM secret_shares WHERE token_hash = ? AND expires_at > ?`, tokenHash, now.UnixNano()).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrSecretShareNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("store: peek secret share: %w", err)
	}
	return time.Unix(0, expires).UTC(), nil
}

// ListSecretShares returns the owner's unexpired shares, newest first, without ciphertext.
func (db *DB) ListSecretShares(ctx context.Context, ownerType, ownerID string, now time.Time) ([]SecretShare, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, source, created_at, expires_at FROM secret_shares
		WHERE owner_type = ? AND owner_id = ? AND expires_at > ?
		ORDER BY created_at DESC, id LIMIT 500
	`, ownerType, ownerID, now.UnixNano())
	if err != nil {
		return nil, fmt.Errorf("store: list secret shares: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SecretShare
	for rows.Next() {
		var s SecretShare
		var created, expires int64
		if err := rows.Scan(&s.ID, &s.Source, &created, &expires); err != nil {
			return nil, fmt.Errorf("store: scan secret share: %w", err)
		}
		s.OwnerType, s.OwnerID = ownerType, ownerID
		s.CreatedAt = time.Unix(0, created).UTC()
		s.ExpiresAt = time.Unix(0, expires).UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}

// RevokeSecretShare deletes one of the owner's shares, ErrSecretShareNotFound when it is not theirs or is gone.
func (db *DB) RevokeSecretShare(ctx context.Context, ownerType, ownerID, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM secret_shares WHERE id = ? AND owner_type = ? AND owner_id = ?`, id, ownerType, ownerID)
	if err != nil {
		return fmt.Errorf("store: revoke secret share: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSecretShareNotFound
	}
	return nil
}

// PurgeExpiredSecretShares deletes shares past their expiry and reports how many went.
func (db *DB) PurgeExpiredSecretShares(ctx context.Context, now time.Time) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM secret_shares WHERE expires_at <= ?`, now.UnixNano())
	if err != nil {
		return 0, fmt.Errorf("store: purge expired secret shares: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
