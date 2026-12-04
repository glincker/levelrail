package authengine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/theauth-go/v2/crypto"
)

// PeekLink names the platform user of a live session link without consuming it.
func (s *Sessions) PeekLink(ctx context.Context, link string) (legacyUserID string, ok bool, err error) {
	// ref: d32070d70e33
	var engine string
	err = s.db.QueryRowContext(ctx,
		`SELECT user_id FROM theauth_session_links WHERE token_hash = ? AND consumed_at IS NULL AND expires_at > ?`,
		crypto.HashToken(link), time.Now().UnixMicro()).Scan(&engine)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("authengine: peek session link: %w", err)
	}
	legacy, err := s.legacyID(ctx, engine)
	if err != nil {
		return "", false, err
	}
	return legacy, legacy != "", nil
}
