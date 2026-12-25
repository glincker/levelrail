package authengine

import (
	"context"
	"fmt"
	"time"
)

// IssueSessionTTL is IssueSession with its own lifetime. The library has one global
// session TTL, so the shorter expiry is written to the session row, where it survives restarts.
func (s *Sessions) IssueSessionTTL(ctx context.Context, u LegacyUser, userAgent, ip string, ttl time.Duration) (string, error) {
	tok, err := s.IssueSession(ctx, u, userAgent, ip)
	if err != nil {
		return "", err
	}
	if err := s.SetSessionExpiry(ctx, tok, time.Now().Add(ttl)); err != nil {
		s.Revoke(ctx, tok)
		return "", err
	}
	return tok, nil
}

// SetSessionExpiry moves the hard end of the session tok names.
func (s *Sessions) SetSessionExpiry(ctx context.Context, tok string, expires time.Time) error {
	sid, ok := s.SessionIDFor(ctx, tok)
	if !ok {
		return fmt.Errorf("authengine: new session not found")
	}
	// The library stores times as microseconds since the epoch.
	if _, err := s.db.ExecContext(ctx, `UPDATE theauth_sessions SET expires_at = ? WHERE id = ?`, expires.UnixMicro(), sid); err != nil {
		return fmt.Errorf("authengine: set session expiry: %w", err)
	}
	return nil
}

// LiveSessionCounts reports how many full sessions are live and how many people hold them.
func (s *Sessions) LiveSessionCounts(ctx context.Context, now time.Time) (sessions, people int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT user_id) FROM theauth_sessions
		WHERE revoked_at IS NULL AND expires_at > ? AND auth_level IN ('', 'full')`, now.UnixMicro()).Scan(&sessions, &people)
	if err != nil {
		return 0, 0, fmt.Errorf("authengine: count live sessions: %w", err)
	}
	return sessions, people, nil
}
