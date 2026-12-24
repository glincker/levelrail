package store

import (
	"context"
	"errors"
	"time"
)

// ErrCloudflareHubNotFound means no primary Cloudflare account is connected.
var ErrCloudflareHubNotFound = errors.New("store: cloudflare hub not connected")

// CloudflareHub is one Cloudflare connection. It carries the secret reference and the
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

// GetCloudflareHub returns the primary account or ErrCloudflareHubNotFound.
func (db *DB) GetCloudflareHub(ctx context.Context) (*CloudflareHub, error) {
	a, err := db.GetCloudflareAccount(ctx, CloudflarePrimaryAccountID)
	if errors.Is(err, ErrCloudflareAccountNotFound) {
		return nil, ErrCloudflareHubNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a.CloudflareHub, nil
}

// SaveCloudflareHub inserts or replaces the primary account, keeping its name and first created_at.
func (db *DB) SaveCloudflareHub(ctx context.Context, h CloudflareHub) error {
	return db.SaveCloudflareAccount(ctx, CloudflareAccount{ID: CloudflarePrimaryAccountID, CloudflareHub: h})
}

// DeleteCloudflareHub removes the primary account; it is a no-op when none exists.
func (db *DB) DeleteCloudflareHub(ctx context.Context) error {
	return db.DeleteCloudflareAccount(ctx, CloudflarePrimaryAccountID)
}
