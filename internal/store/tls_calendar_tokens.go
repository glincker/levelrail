package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// TLSCalendarToken is one expiry calendar feed token; the plaintext is never stored.
type TLSCalendarToken struct {
	ID         string
	Name       string
	TokenHash  string
	Scope      string
	CreatedAt  time.Time
	CreatedBy  string
	LastUsedAt time.Time
}

// CreateTLSCalendarToken stores a new feed token by its hash.
func (db *DB) CreateTLSCalendarToken(ctx context.Context, t TLSCalendarToken) error {
	// ref: 487a9b2321ba
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tls_calendar_tokens (id, name, token_hash, scope, created_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?)
	`, t.ID, t.Name, t.TokenHash, t.Scope, formatTime(t.CreatedAt), t.CreatedBy); err != nil {
		return fmt.Errorf("store: create tls calendar token: %w", err)
	}
	return nil
}

// ListTLSCalendarTokens returns the tokens not revoked, oldest first, with their hashes.
func (db *DB) ListTLSCalendarTokens(ctx context.Context) ([]TLSCalendarToken, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, name, token_hash, scope, created_at, created_by, last_used_at
		FROM tls_calendar_tokens WHERE revoked_at = '' ORDER BY created_at, id
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list tls calendar tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TLSCalendarToken
	for rows.Next() {
		var t TLSCalendarToken
		var created, used string
		if err := rows.Scan(&t.ID, &t.Name, &t.TokenHash, &t.Scope, &created, &t.CreatedBy, &used); err != nil {
			return nil, fmt.Errorf("store: scan tls calendar token: %w", err)
		}
		t.CreatedAt, t.LastUsedAt = parseTimeOrZero(created), parseTimeOrZero(used)
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeTLSCalendarToken revokes a token; found is false when it is unknown or already revoked.
func (db *DB) RevokeTLSCalendarToken(ctx context.Context, id string, now time.Time) (found bool, err error) {
	res, err := db.ExecContext(ctx, `UPDATE tls_calendar_tokens SET revoked_at = ? WHERE id = ? AND revoked_at = ''`, formatTime(now), id)
	if err != nil {
		return false, fmt.Errorf("store: revoke tls calendar token: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// TouchTLSCalendarToken records the last time a feed token was used.
func (db *DB) TouchTLSCalendarToken(ctx context.Context, id string, now time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE tls_calendar_tokens SET last_used_at = ? WHERE id = ?`, formatTime(now), id); err != nil {
		return fmt.Errorf("store: touch tls calendar token: %w", err)
	}
	return nil
}

// GetTLSDigestLastSent returns when the weekly digest last went out, zero when never.
func (db *DB) GetTLSDigestLastSent(ctx context.Context) (time.Time, error) {
	var s string
	err := db.QueryRowContext(ctx, `SELECT last_sent_at FROM tls_digest_state WHERE id = 1`).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("store: read tls digest state: %w", err)
	}
	return parseTimeOrZero(s), nil
}

// SetTLSDigestLastSent records the time the weekly digest went out.
func (db *DB) SetTLSDigestLastSent(ctx context.Context, at time.Time) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tls_digest_state (id, last_sent_at) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET last_sent_at = excluded.last_sent_at
	`, formatTime(at)); err != nil {
		return fmt.Errorf("store: save tls digest state: %w", err)
	}
	return nil
}

// ClaimTLSDigest moves the last-sent time from prev to now in one conditional write,
// so of several control planes sharing a database only one gets true.
func (db *DB) ClaimTLSDigest(ctx context.Context, prev, now time.Time) (bool, error) {
	var res sql.Result
	var err error
	if prev.IsZero() {
		res, err = db.ExecContext(ctx, `INSERT INTO tls_digest_state (id, last_sent_at) VALUES (1, ?) ON CONFLICT (id) DO NOTHING`, formatTime(now))
	} else {
		res, err = db.ExecContext(ctx, `UPDATE tls_digest_state SET last_sent_at = ? WHERE id = 1 AND last_sent_at = ?`, formatTime(now), formatTime(prev))
	}
	if err != nil {
		return false, fmt.Errorf("store: claim tls digest: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ReleaseTLSDigest undoes a claim when nothing was sent, so the next tick tries again.
func (db *DB) ReleaseTLSDigest(ctx context.Context, claimed, prev time.Time) error {
	var err error
	if prev.IsZero() {
		_, err = db.ExecContext(ctx, `DELETE FROM tls_digest_state WHERE id = 1 AND last_sent_at = ?`, formatTime(claimed))
	} else {
		_, err = db.ExecContext(ctx, `UPDATE tls_digest_state SET last_sent_at = ? WHERE id = 1 AND last_sent_at = ?`, formatTime(prev), formatTime(claimed))
	}
	if err != nil {
		return fmt.Errorf("store: release tls digest: %w", err)
	}
	return nil
}

// TLSCalendarUIDKey returns the key for calendar event ids, creating it on first use.
func (db *DB) TLSCalendarUIDKey(ctx context.Context) ([]byte, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("store: generate calendar key: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO tls_calendar_uid_key (id, key) VALUES (1, ?) ON CONFLICT (id) DO NOTHING`, hex.EncodeToString(buf)); err != nil {
		return nil, fmt.Errorf("store: save calendar key: %w", err)
	}
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT key FROM tls_calendar_uid_key WHERE id = 1`).Scan(&stored); err != nil {
		return nil, fmt.Errorf("store: read calendar key: %w", err)
	}
	return hex.DecodeString(stored)
}
