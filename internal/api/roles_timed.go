package api

import (
	"context"
	"encoding/json"
	"errors"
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
	if rt.roles == nil || userID == "" {
		return nil
	}
	done, err := rt.roles.RevertExpiredRoleGrants(r.Context(), userID, time.Now())
	if err != nil {
		return err
	}
	rt.auditRoleGrantExpiries(r.Context(), done)
	return nil
}

// auditRoleGrantExpiries writes one system-actor row per expired grant.
func (rt *Router) auditRoleGrantExpiries(ctx context.Context, done []store.RoleGrant) {
	if rt.auditLog == nil {
		return
	}
	for _, g := range done {
		id, err := store.NewAuditEntryID()
		if err != nil {
			continue
		}
		raw, _ := json.Marshal(map[string]any{"user_id": g.UserID, "role_id": g.RoleID, "returned_to": g.PriorRoleID, "granted_by": g.GrantedBy})
		entry := store.AuditEntry{
			ID: id, ActorType: auditActorSystem, ActorID: "role-grant-expiry", ActorName: "system", Ability: AbilityWrite,
			Method: "SYSTEM", Path: "role-grant-expiry", StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()),
			Action: auditActionRoleGrantExpired, Detail: string(raw),
		}
		if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
			rt.logger.Error("api: audit role grant expiry failed")
		}
	}
}

// RunRoleGrantSweeper ends due grants for every user on interval, so access ends even for
// users who send no request.
func (rt *Router) RunRoleGrantSweeper(ctx context.Context, interval time.Duration) error {
	return footprint.Every(ctx, "role grant sweep", interval, rt.logger, func(ctx context.Context) error {
		if rt.roles == nil {
			return nil
		}
		done, err := rt.roles.RevertExpiredRoleGrants(ctx, "", time.Now())
		if err != nil {
			return err
		}
		rt.auditRoleGrantExpiries(ctx, done)
		return nil
	})
}

// clampToOwnerAbilities limits a credential that snapshots abilities to what its owner holds
// now, for owners who ever had a time-boxed grant, so expiry also ends tokens minted under it.
func (rt *Router) clampToOwnerAbilities(ctx context.Context, ownerID string, abilities []string) []string {
	if rt.roles == nil || rt.auth == nil || ownerID == "" {
		return abilities
	}
	had, err := rt.roles.UserHasRoleGrants(ctx, ownerID)
	if err != nil {
		return nil
	}
	if !had {
		return abilities
	}
	owner, err := rt.auth.GetUserByID(ctx, ownerID)
	if err != nil {
		return nil
	}
	if hasAbility(owner.Abilities, AbilityRoot) {
		return abilities
	}
	kept := make([]string, 0, len(abilities))
	for _, a := range abilities {
		if slices.Contains(owner.Abilities, a) {
			kept = append(kept, a)
		}
	}
	return kept
}

// auditRoleGrantRevoked records a temporary grant ended early by a permanent assignment.
func (rt *Router) auditRoleGrantRevoked(r *http.Request, g store.RoleGrant) {
	_, actorID, _, _ := rt.currentActor(r)
	rt.saveActionAudit(r.Context(), r, auditActionRoleGrantRevoked, auditActorSession, actorID, http.StatusOK, map[string]any{
		"user_id": g.UserID, "role_id": g.RoleID, "returned_to": g.PriorRoleID,
	})
}
