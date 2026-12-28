package store

import (
	"context"
	"fmt"
)

// RenewTeamInvite replaces the token and lifetime of an invite that was neither accepted nor revoked.
func (db *DB) RenewTeamInvite(ctx context.Context, inv TeamInvite) error {
	// ref: c0c057000b2d
	res, err := db.ExecContext(ctx, `
		UPDATE team_invites SET token_hash = ?, created_at = ?, expires_at = ?, created_by = ?, issuer_token_id = ?
		WHERE id = ? AND team_id = ? AND accepted_at IS NULL AND revoked_at IS NULL`,
		inv.TokenHash, formatTime(inv.CreatedAt), formatTime(inv.ExpiresAt), inv.CreatedBy, inv.IssuerTokenID, inv.ID, inv.TeamID)
	if err != nil {
		return fmt.Errorf("store: renew team invite: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTeamInviteInvalid
	}
	return nil
}
