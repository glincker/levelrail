package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrCloudflareHubNotFound means no Cloudflare token is connected.
var ErrCloudflareHubNotFound = errors.New("store: cloudflare hub not connected")

// CloudflareHub is the single Cloudflare connection. It carries the secret reference and the
// last check as JSON, never the token.
type CloudflareHub struct {
	SecretRef string
	TokenType string
	AccountID string
	LastCheck string
	CheckedAt time.Time
	ExpiresAt time.Time
	NotBefore time.Time
	CreatedAt time.Time
}

func hubTime(t time.Time) string {
	// ref: bb1b1f68e686
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func parseHubTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// GetCloudflareHub returns the connection or ErrCloudflareHubNotFound.
func (db *DB) GetCloudflareHub(ctx context.Context) (*CloudflareHub, error) {
	var h CloudflareHub
	var checked, expires, before, created string
	err := db.QueryRowContext(ctx, `SELECT secret_ref, token_type, account_id, last_check, checked_at, expires_at, not_before, created_at
		FROM cloudflare_hub WHERE id = 1`).Scan(&h.SecretRef, &h.TokenType, &h.AccountID, &h.LastCheck, &checked, &expires, &before, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCloudflareHubNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get cloudflare hub: %w", err)
	}
	h.CheckedAt, h.ExpiresAt, h.NotBefore, h.CreatedAt = parseHubTime(checked), parseHubTime(expires), parseHubTime(before), parseHubTime(created)
	return &h, nil
}

// SaveCloudflareHub inserts or replaces the connection, keeping the first created_at.
func (db *DB) SaveCloudflareHub(ctx context.Context, h CloudflareHub) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := db.ExecContext(ctx, `INSERT INTO cloudflare_hub (id, secret_ref, token_type, account_id, last_check, checked_at, expires_at, not_before, created_at, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET secret_ref = excluded.secret_ref, token_type = excluded.token_type, account_id = excluded.account_id,
			last_check = excluded.last_check, checked_at = excluded.checked_at, expires_at = excluded.expires_at,
			not_before = excluded.not_before, updated_at = excluded.updated_at`,
		h.SecretRef, h.TokenType, h.AccountID, h.LastCheck, hubTime(h.CheckedAt), hubTime(h.ExpiresAt), hubTime(h.NotBefore), now, now)
	if err != nil {
		return fmt.Errorf("store: save cloudflare hub: %w", err)
	}
	return nil
}

// DeleteCloudflareHub removes the connection row; it is a no-op when none exists.
func (db *DB) DeleteCloudflareHub(ctx context.Context) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete cloudflare hub: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM cloudflare_hub WHERE id = 1`); err != nil {
		return fmt.Errorf("store: delete cloudflare hub: %w", err)
	}
	if err := forgetConnectionRef(ctx, tx, ConnectionRefCloudflareHub); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete cloudflare hub: %w", err)
	}
	return nil
}
