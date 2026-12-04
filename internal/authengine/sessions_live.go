package authengine

import (
	"context"
	"fmt"
	"time"
)

// AnyLive reports whether any account holds a live session on this instance.
func (s *Sessions) AnyLive(ctx context.Context) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM theauth_sessions WHERE revoked_at IS NULL AND expires_at > ?)`,
		time.Now().UnixMicro()).Scan(&n); err != nil {
		return false, fmt.Errorf("authengine: check live sessions: %w", err)
	}
	return n != 0, nil
}
