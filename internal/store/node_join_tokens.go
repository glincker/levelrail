package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// NodeJoinToken is a one-time credential (ADR 003: "the control plane
// issues a one-time join token, agent exchanges it for a client
// certificate") an operator pastes into a new node's enrollment
// command. Only the hash is ever stored here, the same shape
// APIToken/api_tokens (0007) already established: the plaintext is
// generated once by internal/api, shown to the operator once, and never
// recoverable from this table again.
type NodeJoinToken struct {
	ID        string
	TokenHash string
	CreatedAt time.Time
	ExpiresAt time.Time
	// UsedAt is nil until the token is exchanged for a node enrollment.
	// Single-use is enforced by MarkNodeJoinTokenUsed's
	// atomic conditional UPDATE, not by application code checking this
	// field first: two concurrent exchange attempts racing on the same
	// token must not both succeed, the identical concurrency hazard
	// store.CreateUser's own doc comment documents for first-run
	// registration.
	UsedAt *time.Time
	// Purpose is NodeJoinTokenPurposeEnroll (new node) or
	// NodeJoinTokenPurposeReenroll (new certificate for NodeID).
	Purpose string
	NodeID  string
	// BuildTrust is the builder tier the enrolled node lands with; empty means server.
	BuildTrust string
	// OwnerID is the user who minted a personal builder token, empty otherwise.
	OwnerID string
}

// Join token purposes.
const (
	NodeJoinTokenPurposeEnroll   = "enroll"
	NodeJoinTokenPurposeReenroll = "reenroll"
)

// ErrNodeJoinTokenNotFound is returned by GetNodeJoinTokenByHash and
// MarkNodeJoinTokenUsed when no token matches.
var ErrNodeJoinTokenNotFound = errors.New("store: node join token not found")

// ErrNodeJoinTokenAlreadyUsed is MarkNodeJoinTokenUsed's failure mode
// when the token has already been exchanged once.
var ErrNodeJoinTokenAlreadyUsed = errors.New("store: node join token already used")

// SaveNodeJoinToken inserts a new join token row.
func (db *DB) SaveNodeJoinToken(ctx context.Context, t NodeJoinToken) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO node_join_tokens (id, token_hash, created_at, expires_at, purpose, node_id, build_trust, owner_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, t.ID, t.TokenHash, formatTime(t.CreatedAt), formatTime(t.ExpiresAt), joinTokenPurposeOrDefault(t.Purpose), nullIfEmpty(t.NodeID), buildTrustOrDefault(t.BuildTrust), t.OwnerID)
	if err != nil {
		return fmt.Errorf("store: save node join token %q: %w", t.ID, err)
	}
	return nil
}

// GetNodeJoinTokenByHash returns the token row matching hash, used or
// not, expired or not: deciding whether a token is currently redeemable
// is the caller's job (internal/api's enrollment handler),
// matching GetAPITokenByHash's identical "pure lookup, not a decision"
// separation.
func (db *DB) GetNodeJoinTokenByHash(ctx context.Context, hash string) (*NodeJoinToken, error) {
	row := db.QueryRowContext(ctx, `
		SELECT id, token_hash, created_at, expires_at, used_at, purpose, COALESCE(node_id, ''), build_trust, owner_id
		FROM node_join_tokens WHERE token_hash = ?
	`, hash)
	t, err := scanNodeJoinToken(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNodeJoinTokenNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get node join token by hash: %w", err)
	}
	return t, nil
}

// LatestUnusedReenrollTokenExpiry is the furthest expiry of nodeID's unredeemed re-enroll tokens, zero when there is none.
func (db *DB) LatestUnusedReenrollTokenExpiry(ctx context.Context, nodeID string) (time.Time, error) {
	rows, err := db.QueryContext(ctx, `SELECT expires_at FROM node_join_tokens WHERE node_id = ? AND purpose = ? AND used_at IS NULL`, nodeID, NodeJoinTokenPurposeReenroll)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: list reenroll tokens of %q: %w", nodeID, err)
	}
	defer func() { _ = rows.Close() }()
	var latest time.Time
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return time.Time{}, fmt.Errorf("store: scan reenroll token expiry: %w", err)
		}
		at, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return time.Time{}, fmt.Errorf("store: parse reenroll token expiry: %w", err)
		}
		if at.After(latest) {
			latest = at
		}
	}
	if err := rows.Err(); err != nil {
		return time.Time{}, fmt.Errorf("store: list reenroll tokens of %q: %w", nodeID, err)
	}
	return latest, nil
}

// MarkNodeJoinTokenUsed atomically marks id as exchanged, failing with
// ErrNodeJoinTokenAlreadyUsed if it already was: the conditional
// `WHERE used_at IS NULL` is what makes this safe under concurrent
// exchange attempts on the same token, the database deciding which
// caller wins rather than a check-then-act race in application code.
func (db *DB) MarkNodeJoinTokenUsed(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE node_join_tokens SET used_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ? AND used_at IS NULL
	`, id)
	if err != nil {
		return fmt.Errorf("store: mark node join token %q used: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: mark node join token %q used: rows affected: %w", id, err)
	}
	if n == 1 {
		return nil
	}

	// No rows changed: either this token never existed, or it was
	// already used (possibly by a concurrent caller that won the race).
	// Distinguish the two with a follow-up read, the same pattern
	// RevokeAPIToken already applies to its own conditional UPDATE.
	existing, err := db.getNodeJoinTokenByID(ctx, id)
	if err != nil {
		return fmt.Errorf("store: mark node join token %q used: %w", id, err)
	}
	if existing == nil {
		return ErrNodeJoinTokenNotFound
	}
	return ErrNodeJoinTokenAlreadyUsed
}

// ReleaseNodeJoinToken makes a token spent by a failed enrollment usable again.
func (db *DB) ReleaseNodeJoinToken(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `UPDATE node_join_tokens SET used_at = NULL WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: release node join token %q: %w", id, err)
	}
	return nil
}

func (db *DB) getNodeJoinTokenByID(ctx context.Context, id string) (*NodeJoinToken, error) {
	row := db.QueryRowContext(ctx, `
		SELECT id, token_hash, created_at, expires_at, used_at, purpose, COALESCE(node_id, ''), build_trust, owner_id
		FROM node_join_tokens WHERE id = ?
	`, id)
	t, err := scanNodeJoinToken(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

func scanNodeJoinToken(scan func(dest ...any) error) (*NodeJoinToken, error) {
	var (
		t                  NodeJoinToken
		createdAt, expires string
		usedAt             sql.NullString
	)
	if err := scan(&t.ID, &t.TokenHash, &createdAt, &expires, &usedAt, &t.Purpose, &t.NodeID, &t.BuildTrust, &t.OwnerID); err != nil {
		return nil, err
	}
	var err error
	t.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	t.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires)
	if err != nil {
		return nil, fmt.Errorf("parse expires_at: %w", err)
	}
	t.UsedAt, err = parseTimePtr(usedAt)
	if err != nil {
		return nil, fmt.Errorf("parse used_at: %w", err)
	}
	return &t, nil
}

func joinTokenPurposeOrDefault(p string) string {
	if p == "" {
		return NodeJoinTokenPurposeEnroll
	}
	return p
}

func nullIfEmpty(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func buildTrustOrDefault(v string) string {
	if v == "" {
		return BuildTrustServer
	}
	return v
}
