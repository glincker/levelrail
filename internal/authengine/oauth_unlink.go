package authengine

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// UnlinkAccount removes a provider from both identity tables or from neither, and
// returns store.ErrOAuthIdentityNotFound when there was nothing to remove.
func (e *Engine) UnlinkAccount(ctx context.Context, legacyUserID, provider string) error {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("authengine: unlink account: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var removed int64
	for _, q := range []struct{ query, userID string }{
		{`DELETE FROM theauth_oauth_accounts WHERE user_id = (SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?) AND provider = ?`, legacyUserID},
		{`DELETE FROM user_oauth_identities WHERE user_id = ? AND provider = ?`, legacyUserID},
	} {
		res, err := tx.ExecContext(ctx, q.query, q.userID, provider)
		if err != nil {
			return fmt.Errorf("authengine: unlink account: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("authengine: unlink account: %w", err)
		}
		removed += n
	}
	if removed == 0 {
		return store.ErrOAuthIdentityNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("authengine: unlink account: %w", err)
	}
	return nil
}

// SAMLConnectionIDs is the set of SAML connections a platform user holds an identity on.
func (e *Engine) SAMLConnectionIDs(ctx context.Context, legacyUserID string) (map[string]bool, error) {
	rows, err := e.db.QueryContext(ctx, `SELECT connection_id FROM theauth_saml_identities
		WHERE user_id = (SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?)`, legacyUserID)
	if err != nil {
		return nil, fmt.Errorf("authengine: saml identities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("authengine: saml identities: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}
