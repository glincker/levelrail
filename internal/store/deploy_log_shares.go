package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrDeployLogShareNotFound covers unknown, expired and revoked links alike.
var ErrDeployLogShareNotFound = errors.New("store: deploy log share not found")

// DeployLogShare is one read-only link to a single deploy log. The token itself is never stored.
type DeployLogShare struct {
	ID        string
	TokenHash string
	AppName   string
	// AppIncarnation ties the link to one life of the app, so a re-created app never revives it.
	AppIncarnation string
	DeployID       string
	CreatedBy      string
	CreatedAt      time.Time
	ExpiresAt      time.Time
	ViewCount      int64
	LastViewedAt   *time.Time
}

// shareTime is fixed width so text comparisons in SQL order like the instants they stand for.
func shareTime(t time.Time) string {
	// ref: 9729e9e0aaf2
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

// CreateDeployLogShare stores a new link by the hash of its token.
func (db *DB) CreateDeployLogShare(ctx context.Context, s DeployLogShare) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO deploy_log_shares (id, token_hash, app_name, deploy_id, created_by, created_at, expires_at, app_incarnation) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.TokenHash, s.AppName, s.DeployID, s.CreatedBy, shareTime(s.CreatedAt), shareTime(s.ExpiresAt), s.AppIncarnation); err != nil {
		return fmt.Errorf("store: create deploy log share: %w", err)
	}
	return nil
}

// ResolveDeployLogShare returns a live link. The hash is compared again in constant time after the indexed lookup.
func (db *DB) ResolveDeployLogShare(ctx context.Context, tokenHash string, now time.Time) (DeployLogShare, error) {
	var s DeployLogShare
	var created, expires string
	err := db.QueryRowContext(ctx, `SELECT id, token_hash, app_name, deploy_id, created_by, created_at, expires_at, app_incarnation FROM deploy_log_shares WHERE token_hash = ? AND revoked_at IS NULL`, tokenHash).
		Scan(&s.ID, &s.TokenHash, &s.AppName, &s.DeployID, &s.CreatedBy, &created, &expires, &s.AppIncarnation)
	if errors.Is(err, sql.ErrNoRows) {
		return DeployLogShare{}, ErrDeployLogShareNotFound
	}
	if err != nil {
		return DeployLogShare{}, fmt.Errorf("store: resolve deploy log share: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(s.TokenHash), []byte(tokenHash)) != 1 {
		return DeployLogShare{}, ErrDeployLogShareNotFound
	}
	until, err := time.Parse(time.RFC3339Nano, expires)
	if err != nil || !now.Before(until) {
		return DeployLogShare{}, ErrDeployLogShareNotFound
	}
	s.ExpiresAt = until
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return s, nil
}

// ListDeployLogShares returns the live links of an app, newest first.
func (db *DB) ListDeployLogShares(ctx context.Context, app string, now time.Time) ([]DeployLogShare, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, app_name, deploy_id, created_by, created_at, expires_at, view_count, last_viewed_at FROM deploy_log_shares WHERE app_name = ? AND revoked_at IS NULL ORDER BY created_at DESC, id`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list deploy log shares: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployLogShare
	for rows.Next() {
		var s DeployLogShare
		var created, expires string
		var viewed sql.NullString
		if err := rows.Scan(&s.ID, &s.AppName, &s.DeployID, &s.CreatedBy, &created, &expires, &s.ViewCount, &viewed); err != nil {
			return nil, fmt.Errorf("store: scan deploy log share: %w", err)
		}
		s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		s.ExpiresAt, _ = time.Parse(time.RFC3339Nano, expires)
		if !now.Before(s.ExpiresAt) {
			continue
		}
		if s.LastViewedAt, err = parseTimePtr(viewed); err != nil {
			return nil, fmt.Errorf("store: parse deploy log share view time: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RevokeDeployLogShare revokes one live link of an app and reports whether it existed.
func (db *DB) RevokeDeployLogShare(ctx context.Context, app, id string, now time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE deploy_log_shares SET revoked_at = ? WHERE id = ? AND app_name = ? AND revoked_at IS NULL`, shareTime(now), id, app)
	if err != nil {
		return false, fmt.Errorf("store: revoke deploy log share: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RecordDeployLogShareView counts a view and reports whether it is the first one inside the audit window,
// so a burst of views writes one audit entry.
func (db *DB) RecordDeployLogShareView(ctx context.Context, id string, now time.Time, window time.Duration) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE deploy_log_shares SET last_audited_at = ? WHERE id = ? AND last_audited_at < ?`,
		shareTime(now), id, shareTime(now.Add(-window)))
	if err != nil {
		return false, fmt.Errorf("store: audit deploy log share view: %w", err)
	}
	first, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE deploy_log_shares SET view_count = view_count + 1, last_viewed_at = ? WHERE id = ?`, shareTime(now), id); err != nil {
		return false, fmt.Errorf("store: count deploy log share view: %w", err)
	}
	return first > 0, nil
}
