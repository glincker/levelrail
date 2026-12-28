package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionRoleGrantTimed   = "role.grant_timed"
	auditActionRoleGrantExpired = "role.grant_expired"
	auditActionRoleGrantRevoked = "role.grant_revoked"
	errCodeRoleGrantDuration    = "role_grant_duration_invalid"
	roleGrantStepUpScope        = "roles"
)

// grantTimedRole validates, proves a fresh step-up, then stores the temporary grant.
// It reports false after writing the refusal.
func (rt *Router) grantTimedRole(w http.ResponseWriter, r *http.Request, userID string, role store.Role, req setUserRoleRequest) bool {
	d, err := time.ParseDuration(req.ExpiresIn)
	limit := 720 * time.Hour
	if rt.runtimeSettings != nil {
		if v := rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyRoleGrantMaxDuration); v > 0 {
			limit = v
		}
	}
	if err != nil || d < time.Minute || d > limit {
		writeCodedError(w, http.StatusBadRequest, errCodeRoleGrantDuration, "expires_in must be a duration between 1m and "+limit.String())
		return false
	}
	actor, ok := rt.stepUpOwner(w, r, req.StepUp, roleGrantStepUpScope, "grant a temporary role", "a temporary role grant")
	if !ok {
		return false
	}
	if err := rt.expireRoleGrants(r, userID); err != nil {
		rt.internalError(w, "api: expire role grants", err)
		return false
	}
	now := time.Now()
	g, err := rt.roles.GrantTimedRole(r.Context(), userID, role.ID, actor, now.Add(d), now)
	switch {
	case errors.Is(err, store.ErrNoPriorRole):
		writeCodedError(w, http.StatusConflict, "role_grant_no_prior_role", "the user has no role to return to: assign a permanent role first")
		return false
	case errors.Is(err, store.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "user not found")
		return false
	case err != nil:
		rt.writeRoleStoreError(w, "grant timed role", err)
		return false
	}
	rt.saveActionAudit(r.Context(), r, auditActionRoleGrantTimed, auditActorSession, actor, http.StatusOK, map[string]any{
		"user_id": userID, "role_id": role.ID, "prior_role_id": g.PriorRoleID, "expires_at": g.ExpiresAt.Format(time.RFC3339),
	})
	return true
}

// expireRoleGrants returns the user to the prior role when a grant is due. It runs before
// abilities are read on a request, so a cached session never outlives the grant. A failure
// is returned so the caller refuses the request instead of serving stale access.
func (rt *Router) expireRoleGrants(r *http.Request, userID string) error {
	return rt.expireRoleGrantsCtx(r.Context(), userID)
}

// expireRoleGrantsCtx is expireRoleGrants for callers without a request.
func (rt *Router) expireRoleGrantsCtx(ctx context.Context, userID string) error {
	if rt.roles == nil || userID == "" {
		return nil
	}
	_, err := rt.roles.RevertExpiredRoleGrants(ctx, userID, time.Now())
	if err != nil {
		return err
	}
	return nil
}

// sweepRoleGrants ends every due grant and audits each as the system actor.
func (rt *Router) sweepRoleGrants(ctx context.Context) error {
	if rt.roles == nil {
		return nil
	}
	_, err := rt.roles.RevertExpiredRoleGrants(ctx, "", time.Now())
	if err != nil {
		return err
	}
	return nil
}

// RunRoleGrantSweeper ends due grants for every user once at startup and then on interval,
// so access ends even for users who send no request and grants due while the server was down.
func (rt *Router) RunRoleGrantSweeper(ctx context.Context, interval time.Duration) error {
	if err := rt.sweepRoleGrants(ctx); err != nil {
		rt.logger.Error("api: startup role grant sweep failed", slog.String("error", err.Error()))
	}
	return footprint.Every(ctx, "role grant sweep", interval, rt.logger, rt.sweepRoleGrants)
}

// clampToOwnerAbilities limits a credential that snapshots abilities to what its owner holds
// now, so lowering or expiring the owner's access also reaches tokens minted before it.
// A failed lookup leaves nothing.
func (rt *Router) clampToOwnerAbilities(ctx context.Context, ownerID string, abilities []string) []string {
	kept, err := rt.readOwnerClamp(ctx, ownerID, abilities)
	if err != nil {
		return nil
	}
	return kept
}

// readOwnerClamp is clampToOwnerAbilities for callers that must tell lost abilities from a failed lookup.
func (rt *Router) readOwnerClamp(ctx context.Context, ownerID string, abilities []string) ([]string, error) {
	if rt.auth == nil || ownerID == "" {
		return abilities, nil
	}
	if rt.roles != nil {
		had, err := rt.roles.UserHasRoleGrants(ctx, ownerID)
		if err != nil {
			return nil, fmt.Errorf("read owner grants: %w", err)
		}
		if had {
			// A token must not outrun a due grant that no request or sweep has ended yet.
			if err := rt.expireRoleGrantsCtx(ctx, ownerID); err != nil {
				return nil, fmt.Errorf("end expired grants: %w", err)
			}
		}
	}
	owner, err := rt.auth.GetUserByID(ctx, ownerID)
	if err != nil {
		return nil, fmt.Errorf("load owner: %w", err)
	}
	if hasAbility(owner.Abilities, AbilityRoot) {
		return abilities, nil
	}
	kept := make([]string, 0, len(abilities))
	for _, a := range abilities {
		if ownerStillBacks(owner.Abilities, a) {
			kept = append(kept, a)
		}
	}
	return kept, nil
}

// ownerStillBacks applies the mint rules of the token-only abilities, which no user holds.
func ownerStillBacks(owner []string, ability string) bool {
	switch ability {
	case AbilitySignInApprove:
		return true
	case AbilitySecretsReveal:
		return slices.Contains(owner, AbilityReadSensitive)
	}
	return slices.Contains(owner, ability)
}

// activeGrantEnd returns when the owner's running temporary grant ends, if one runs.
func (rt *Router) activeGrantEnd(ctx context.Context, ownerID string) (time.Time, bool, error) {
	if rt.roles == nil || ownerID == "" {
		return time.Time{}, false, nil
	}
	g, ok, err := rt.roles.ActiveRoleGrant(ctx, ownerID)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return g.ExpiresAt, true, nil
}

// capExpiryAtGrant shortens expires to the owner's grant end so a token never outlives it.
func (rt *Router) capExpiryAtGrant(ctx context.Context, ownerID string, expires *time.Time) (*time.Time, error) {
	end, ok, err := rt.activeGrantEnd(ctx, ownerID)
	if err != nil || !ok {
		return expires, err
	}
	if expires == nil || expires.After(end) {
		return &end, nil
	}
	return expires, nil
}

// auditRoleGrantRevoked records a temporary grant ended early by a permanent assignment.
func (rt *Router) auditRoleGrantRevoked(r *http.Request, g store.RoleGrant) {
	actorType, actorID, _, _ := rt.currentActor(r)
	if actorType != store.PrincipalTypeToken {
		actorType = auditActorSession
	}
	rt.saveActionAudit(r.Context(), r, auditActionRoleGrantRevoked, actorType, actorID, http.StatusOK, map[string]any{
		"user_id": g.UserID, "role_id": g.RoleID, "returned_to": g.PriorRoleID,
	})
}
