package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ExpiringSecret names one app secret with an expiry date. WarnedDays is the
// smallest warning tier already alerted, nil when none was. Never a value.
type ExpiringSecret struct {
	App        string
	Key        string
	ExpiresAt  time.Time
	WarnedDays *int
}

// SetSecretExpiry sets or clears (nil) the expiry of one app secret and
// resets its warning tier so the new date warns again.
func (db *DB) SetSecretExpiry(ctx context.Context, app, key string, expiresAt *time.Time) error {
	// ref: 3c91e7a04b52
	var v any
	if expiresAt != nil {
		v = expiresAt.UTC().Format(time.RFC3339)
	}
	res, err := db.ExecContext(ctx, `
		UPDATE service_secret_values SET expires_at = ?, expiry_warned_days = NULL
		WHERE service_name = ? AND env_key = ?
	`, v, app, key)
	if err != nil {
		return fmt.Errorf("store: set secret expiry for %q/%q: %w", app, key, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set secret expiry for %q/%q: %w", app, key, err)
	}
	if n == 0 {
		return ErrSecretValueNotFound
	}
	return nil
}

// ListExpiringSecrets returns app secrets whose expiry is before the cutoff
// (already expired ones included), soonest first. limit bounds the rows.
func (db *DB) ListExpiringSecrets(ctx context.Context, before time.Time, limit int) ([]ExpiringSecret, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, env_key, expires_at, expiry_warned_days FROM service_secret_values
		WHERE expires_at IS NOT NULL AND expires_at < ?
		ORDER BY expires_at, service_name, env_key LIMIT ?
	`, before.UTC().Format(time.RFC3339), limit)
	if err != nil {
		return nil, fmt.Errorf("store: list expiring secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ExpiringSecret
	for rows.Next() {
		var s ExpiringSecret
		var raw string
		var warned sql.NullInt64
		if err := rows.Scan(&s.App, &s.Key, &raw, &warned); err != nil {
			return nil, fmt.Errorf("store: scan expiring secret: %w", err)
		}
		t, perr := time.Parse(time.RFC3339, raw)
		if perr != nil {
			return nil, fmt.Errorf("store: parse secret expiry: %w", perr)
		}
		s.ExpiresAt = t
		if warned.Valid {
			w := int(warned.Int64)
			s.WarnedDays = &w
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list expiring secrets: %w", err)
	}
	return out, nil
}

// MarkSecretExpiryWarned records the warning tier just alerted for one secret.
func (db *DB) MarkSecretExpiryWarned(ctx context.Context, app, key string, days int) error {
	if _, err := db.ExecContext(ctx, `
		UPDATE service_secret_values SET expiry_warned_days = ? WHERE service_name = ? AND env_key = ?
	`, days, app, key); err != nil {
		return fmt.Errorf("store: mark secret expiry warned for %q/%q: %w", app, key, err)
	}
	return nil
}
