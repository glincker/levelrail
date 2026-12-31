package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrDomainAPIKeyNotFound means no key matches on that domain.
	ErrDomainAPIKeyNotFound = errors.New("store: domain api key not found")
	// ErrDomainAPIKeyLimit means the domain already holds its maximum of keys.
	ErrDomainAPIKeyLimit = errors.New("store: domain api key limit reached")
)

// DomainKeyGate requires an API key on every request to Domain.
type DomainKeyGate struct {
	Domain     string
	Enabled    bool
	HeaderName string
	UpdatedAt  time.Time
}

// DomainAPIKey is one key of a domain. Only the hash of the key is kept.
type DomainAPIKey struct {
	ID         string
	Domain     string
	Name       string
	KeyHash    string
	KeyPrefix  string
	RPM        int
	DailyQuota int
	ReplacedBy string
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
}

// DomainAPIKeyUsage counts one key's requests on one UTC day.
type DomainAPIKeyUsage struct {
	KeyID   string
	Day     string
	Allowed int64
	Limited int64
}

const domainAPIKeyColumns = `id, domain, name, key_hash, key_prefix, rpm, daily_quota, replaced_by, created_by, created_at, expires_at, revoked_at, last_used_at` //nolint:gosec // column names, not a credential

// GetDomainKeyGate returns domain's key gate, found false when none is stored.
func (db *DB) GetDomainKeyGate(ctx context.Context, domain string) (DomainKeyGate, bool, error) {
	g := DomainKeyGate{Domain: domain}
	var updated string
	err := db.QueryRowContext(ctx, `SELECT enabled, header_name, updated_at FROM domain_key_gates WHERE domain = ?`, domain).Scan(&g.Enabled, &g.HeaderName, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return g, false, nil
	}
	if err != nil {
		return DomainKeyGate{}, false, fmt.Errorf("store: get domain key gate: %w", err)
	}
	g.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return g, true, nil
}

// SetDomainKeyGate upserts a domain's key gate.
func (db *DB) SetDomainKeyGate(ctx context.Context, g DomainKeyGate) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO domain_key_gates (domain, enabled, header_name, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (domain) DO UPDATE SET enabled = excluded.enabled, header_name = excluded.header_name, updated_at = excluded.updated_at
	`, g.Domain, g.Enabled, g.HeaderName, formatTime(g.UpdatedAt))
	if err != nil {
		return fmt.Errorf("store: set domain key gate: %w", err)
	}
	return nil
}

// DeleteDomainKeyGate removes domain's key gate, if any. Its keys stay.
func (db *DB) DeleteDomainKeyGate(ctx context.Context, domain string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM domain_key_gates WHERE domain = ?`, domain); err != nil {
		return fmt.Errorf("store: delete domain key gate: %w", err)
	}
	return nil
}

// ListDomainKeyGates returns every stored key gate, ordered by domain.
func (db *DB) ListDomainKeyGates(ctx context.Context) ([]DomainKeyGate, error) {
	rows, err := db.QueryContext(ctx, `SELECT domain, enabled, header_name, updated_at FROM domain_key_gates ORDER BY domain`)
	if err != nil {
		return nil, fmt.Errorf("store: list domain key gates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DomainKeyGate
	for rows.Next() {
		var g DomainKeyGate
		var updated string
		if err := rows.Scan(&g.Domain, &g.Enabled, &g.HeaderName, &updated); err != nil {
			return nil, fmt.Errorf("store: scan domain key gate: %w", err)
		}
		g.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list domain key gates: %w", err)
	}
	return out, nil
}

func insertDomainAPIKey(ctx context.Context, ex execer, k DomainAPIKey, maxLive int) (int64, error) {
	// The count is part of the insert so concurrent creates cannot pass the limit.
	res, err := ex.ExecContext(ctx, `INSERT INTO domain_api_keys (`+domainAPIKeyColumns+`)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE ? <= 0 OR (SELECT COUNT(*) FROM domain_api_keys WHERE domain = ? AND revoked_at = '' AND replaced_by = ''
			AND (expires_at = '' OR julianday(expires_at) > julianday(?))) < ?`,
		k.ID, k.Domain, k.Name, k.KeyHash, k.KeyPrefix, k.RPM, k.DailyQuota, k.ReplacedBy, k.CreatedBy,
		formatTime(k.CreatedAt), timeOrEmpty(k.ExpiresAt), timeOrEmpty(k.RevokedAt), timeOrEmpty(k.LastUsedAt),
		maxLive, k.Domain, formatTime(k.CreatedAt), maxLive)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CreateDomainAPIKey inserts a key, refusing when the domain already has maxLive.
func (db *DB) CreateDomainAPIKey(ctx context.Context, k DomainAPIKey, maxLive int) error {
	n, err := insertDomainAPIKey(ctx, db, k, maxLive)
	if err != nil {
		return fmt.Errorf("store: create domain api key: %w", err)
	}
	if n == 0 {
		return ErrDomainAPIKeyLimit
	}
	return nil
}

func scanDomainAPIKey(scan func(dest ...any) error) (*DomainAPIKey, error) {
	var (
		k                                 DomainAPIKey
		created, expires, revoked, usedAt string
	)
	if err := scan(&k.ID, &k.Domain, &k.Name, &k.KeyHash, &k.KeyPrefix, &k.RPM, &k.DailyQuota, &k.ReplacedBy, &k.CreatedBy,
		&created, &expires, &revoked, &usedAt); err != nil {
		return nil, err
	}
	var err error
	if k.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	if k.ExpiresAt, err = parseTimeOrNil(expires); err != nil {
		return nil, fmt.Errorf("parse expires_at: %w", err)
	}
	if k.RevokedAt, err = parseTimeOrNil(revoked); err != nil {
		return nil, fmt.Errorf("parse revoked_at: %w", err)
	}
	if k.LastUsedAt, err = parseTimeOrNil(usedAt); err != nil {
		return nil, fmt.Errorf("parse last_used_at: %w", err)
	}
	return &k, nil
}

func (db *DB) getDomainAPIKey(ctx context.Context, where string, args ...any) (*DomainAPIKey, error) {
	k, err := scanDomainAPIKey(db.QueryRowContext(ctx, `SELECT `+domainAPIKeyColumns+` FROM domain_api_keys WHERE `+where, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDomainAPIKeyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get domain api key: %w", err)
	}
	return k, nil
}

// GetDomainAPIKey returns one key of a domain.
func (db *DB) GetDomainAPIKey(ctx context.Context, domain, id string) (*DomainAPIKey, error) {
	return db.getDomainAPIKey(ctx, `domain = ? AND id = ?`, domain, id)
}

// FindDomainAPIKey looks a key up by its hash, on this domain only.
func (db *DB) FindDomainAPIKey(ctx context.Context, domain, keyHash string) (*DomainAPIKey, error) {
	return db.getDomainAPIKey(ctx, `domain = ? AND key_hash = ?`, domain, keyHash)
}

// ListDomainAPIKeys returns every key of a domain, revoked ones included.
func (db *DB) ListDomainAPIKeys(ctx context.Context, domain string) ([]DomainAPIKey, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+domainAPIKeyColumns+` FROM domain_api_keys WHERE domain = ? ORDER BY created_at, id`, domain)
	if err != nil {
		return nil, fmt.Errorf("store: list domain api keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DomainAPIKey
	for rows.Next() {
		k, err := scanDomainAPIKey(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan domain api key: %w", err)
		}
		out = append(out, *k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list domain api keys: %w", err)
	}
	return out, nil
}

// RevokeDomainAPIKey stops a key at once. Idempotent.
func (db *DB) RevokeDomainAPIKey(ctx context.Context, domain, id string, now time.Time) error {
	res, err := db.ExecContext(ctx, `UPDATE domain_api_keys SET revoked_at = CASE WHEN revoked_at = '' THEN ? ELSE revoked_at END WHERE domain = ? AND id = ?`,
		formatTime(now), domain, id)
	if err != nil {
		return fmt.Errorf("store: revoke domain api key: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDomainAPIKeyNotFound
	}
	return nil
}

// RotateDomainAPIKey inserts next and retires oldID: at once when graceUntil is
// nil, otherwise the old key keeps working until then.
func (db *DB) RotateDomainAPIKey(ctx context.Context, oldID string, next DomainAPIKey, graceUntil *time.Time, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin rotate domain api key: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	expires, revoked := "", ""
	if graceUntil == nil {
		revoked = formatTime(now)
	} else {
		expires = formatTime(*graceUntil)
	}
	res, err := tx.ExecContext(ctx, `UPDATE domain_api_keys SET replaced_by = ?, revoked_at = CASE WHEN ? <> '' THEN ? ELSE revoked_at END,
		expires_at = CASE WHEN ? <> '' AND (expires_at = '' OR expires_at > ?) THEN ? ELSE expires_at END
		WHERE domain = ? AND id = ? AND revoked_at = '' AND replaced_by = ''`,
		next.ID, revoked, revoked, expires, expires, expires, next.Domain, oldID)
	if err != nil {
		return fmt.Errorf("store: retire domain api key: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDomainAPIKeyNotFound
	}
	if _, err := insertDomainAPIKey(ctx, tx, next, 0); err != nil {
		return fmt.Errorf("store: insert rotated domain api key: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit rotate domain api key: %w", err)
	}
	return nil
}

// RecordDomainAPIKeyUsage adds request counts and last-use times in one
// transaction. Counts for keys that no longer exist are dropped.
func (db *DB) RecordDomainAPIKeyUsage(ctx context.Context, usage []DomainAPIKeyUsage, lastUsed map[string]time.Time) error {
	if len(usage) == 0 && len(lastUsed) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin domain api key usage: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, u := range usage {
		if _, err := tx.ExecContext(ctx, `INSERT INTO domain_api_key_usage (key_id, day, allowed, limited)
			SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM domain_api_keys WHERE id = ?)
			ON CONFLICT (key_id, day) DO UPDATE SET allowed = allowed + excluded.allowed, limited = limited + excluded.limited`,
			u.KeyID, u.Day, u.Allowed, u.Limited, u.KeyID); err != nil {
			return fmt.Errorf("store: add domain api key usage: %w", err)
		}
	}
	for id, at := range lastUsed {
		ts := formatTime(at)
		if _, err := tx.ExecContext(ctx, `UPDATE domain_api_keys SET last_used_at = ? WHERE id = ? AND last_used_at < ?`, ts, id, ts); err != nil {
			return fmt.Errorf("store: touch domain api key: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit domain api key usage: %w", err)
	}
	return nil
}

func (db *DB) queryDomainAPIKeyUsage(ctx context.Context, where string, args ...any) ([]DomainAPIKeyUsage, error) {
	rows, err := db.QueryContext(ctx, `SELECT key_id, day, allowed, limited FROM domain_api_key_usage WHERE `+where+` ORDER BY day, key_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list domain api key usage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DomainAPIKeyUsage
	for rows.Next() {
		var u DomainAPIKeyUsage
		if err := rows.Scan(&u.KeyID, &u.Day, &u.Allowed, &u.Limited); err != nil {
			return nil, fmt.Errorf("store: scan domain api key usage: %w", err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list domain api key usage: %w", err)
	}
	return out, nil
}

// ListDomainAPIKeyUsage returns one key's daily counts from sinceDay on.
func (db *DB) ListDomainAPIKeyUsage(ctx context.Context, keyID, sinceDay string) ([]DomainAPIKeyUsage, error) {
	return db.queryDomainAPIKeyUsage(ctx, `key_id = ? AND day >= ?`, keyID, sinceDay)
}

// ListDomainAPIKeyUsageForDay returns every key's counts for one day.
func (db *DB) ListDomainAPIKeyUsageForDay(ctx context.Context, day string) ([]DomainAPIKeyUsage, error) {
	return db.queryDomainAPIKeyUsage(ctx, `day = ?`, day)
}

// PruneDomainAPIKeyUsage deletes counts older than beforeDay.
func (db *DB) PruneDomainAPIKeyUsage(ctx context.Context, beforeDay string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM domain_api_key_usage WHERE day < ?`, beforeDay); err != nil {
		return fmt.Errorf("store: prune domain api key usage: %w", err)
	}
	return nil
}
