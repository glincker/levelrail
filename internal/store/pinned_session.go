package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// PinnedSession is a dashboard session minted from an API token session link. Abilities
// are the mint-time snapshot; TokenHash is the hash of the cookie value.
type PinnedSession struct {
	TokenHash   string
	PrincipalID string
	Abilities   []string
	DisplayName string
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// ErrPinnedSessionNotFound is returned when no live pinned session matches.
var ErrPinnedSessionNotFound = errors.New("store: pinned session not found")

// SavePinnedSession stores a session and drops expired ones in the same write.
func (db *DB) SavePinnedSession(ctx context.Context, s PinnedSession) error {
	abilities, err := json.Marshal(nonNilSlice(s.Abilities))
	if err != nil {
		return fmt.Errorf("store: marshal pinned session abilities: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM pinned_sessions WHERE expires_at <= ?`, formatTime(time.Now())); err != nil {
		return fmt.Errorf("store: prune pinned sessions: %w", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO pinned_sessions (token_hash, principal_id, abilities, display_name, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		s.TokenHash, s.PrincipalID, string(abilities), s.DisplayName, formatTime(s.CreatedAt), formatTime(s.ExpiresAt)); err != nil {
		return fmt.Errorf("store: save pinned session: %w", err)
	}
	return nil
}

// GetPinnedSession returns the session for a cookie hash, or ErrPinnedSessionNotFound
// when it is absent or expired.
func (db *DB) GetPinnedSession(ctx context.Context, tokenHash string) (PinnedSession, error) {
	var s PinnedSession
	var abilities, created, expires string
	err := db.reader().QueryRowContext(ctx,
		`SELECT principal_id, abilities, display_name, created_at, expires_at FROM pinned_sessions WHERE token_hash = ?`, tokenHash).
		Scan(&s.PrincipalID, &abilities, &s.DisplayName, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return PinnedSession{}, ErrPinnedSessionNotFound
	}
	if err != nil {
		return PinnedSession{}, fmt.Errorf("store: get pinned session: %w", err)
	}
	if err := json.Unmarshal([]byte(abilities), &s.Abilities); err != nil {
		return PinnedSession{}, fmt.Errorf("store: parse pinned session abilities: %w", err)
	}
	s.TokenHash = tokenHash
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	if s.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
		return PinnedSession{}, fmt.Errorf("store: parse pinned session expiry: %w", err)
	}
	if time.Now().After(s.ExpiresAt) {
		return PinnedSession{}, ErrPinnedSessionNotFound
	}
	return s, nil
}

// DeletePinnedSession ends one session by cookie hash.
func (db *DB) DeletePinnedSession(ctx context.Context, tokenHash string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM pinned_sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("store: delete pinned session: %w", err)
	}
	return nil
}

// DeletePinnedSessionsFor ends every session minted from one API token.
func (db *DB) DeletePinnedSessionsFor(ctx context.Context, principalID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM pinned_sessions WHERE principal_id = ?`, principalID); err != nil {
		return fmt.Errorf("store: delete pinned sessions: %w", err)
	}
	return nil
}

// DeleteAllPinnedSessions ends every session minted from an API token.
func (db *DB) DeleteAllPinnedSessions(ctx context.Context) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM pinned_sessions`)
	if err != nil {
		return 0, fmt.Errorf("store: delete all pinned sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
