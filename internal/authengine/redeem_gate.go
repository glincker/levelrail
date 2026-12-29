package authengine

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// SetRedeemGate lets the caller wait out code redemptions in flight before it lists tokens to revoke.
// Set it before serving requests.
func (e *Engine) SetRedeemGate(gate sync.Locker) { e.redeemGate = gate }

// refuseDisabledOwner drops a just-minted token whose owner can no longer sign in.
func (e *Engine) refuseDisabledOwner(ctx context.Context, rec TokenRecord) error {
	// ref: dfaaa84d201b
	if rec.OwnerLegacyID == "" {
		return nil
	}
	disabled, err := e.UserDisabled(ctx, rec.OwnerLegacyID)
	if err == nil && !disabled {
		return nil
	}
	if rerr := e.RevokeToken(ctx, rec.EngineID); rerr != nil {
		err = errors.Join(err, rerr)
	}
	if err != nil {
		return fmt.Errorf("authengine: redeem owner check: %w", err)
	}
	return ErrDeviceDenied
}
