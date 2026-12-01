package api

import (
	"errors"
	"net/http"
	"time"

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
// abilities are read on a request, so a cached session never outlives the grant.
func (rt *Router) expireRoleGrants(r *http.Request, userID string) {
	if rt.roles == nil || userID == "" {
		return
	}
	done, err := rt.roles.RevertExpiredRoleGrants(r.Context(), userID, time.Now())
	if err != nil {
		rt.logger.Error("api: expire role grants failed")
		return
	}
	for _, g := range done {
		rt.saveActionAudit(r.Context(), r, auditActionRoleGrantExpired, auditActorSession, g.GrantedBy, http.StatusOK, map[string]any{
			"user_id": g.UserID, "role_id": g.RoleID, "returned_to": g.PriorRoleID,
		})
	}
}

// auditRoleGrantRevoked records a temporary grant ended early by a permanent assignment.
func (rt *Router) auditRoleGrantRevoked(r *http.Request, g store.RoleGrant) {
	_, actorID, _, _ := rt.currentActor(r)
	rt.saveActionAudit(r.Context(), r, auditActionRoleGrantRevoked, auditActorSession, actorID, http.StatusOK, map[string]any{
		"user_id": g.UserID, "role_id": g.RoleID, "returned_to": g.PriorRoleID,
	})
}
