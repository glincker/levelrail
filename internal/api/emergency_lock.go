package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	errCodeEmergencyLocked = "emergency_locked"
	// emergencyLockStepUpApp scopes the step-up grant to this action.
	emergencyLockStepUpApp = "emergency-lock"
	emergencyLockConfirm   = "LOCK"
	emergencyUnlockConfirm = "UNLOCK"
	emergencyReasonMax     = 500
	auditActionLock        = "emergency.lock"
	auditActionUnlock      = "emergency.unlock"
)

// emergencyLockStore persists the lock. *store.DB satisfies it.
type emergencyLockStore interface {
	EmergencyLockState(ctx context.Context) (store.EmergencyLock, error)
	SetEmergencyLock(ctx context.Context, by, reason string, now time.Time) error
	ClearEmergencyLock(ctx context.Context, by string, now time.Time) (bool, error)
}

func (rt *Router) emergencyLockDB() emergencyLockStore {
	s, _ := rt.tokens.(emergencyLockStore)
	return s
}

type emergencyLockRequest struct {
	Confirm string       `json:"confirm"`
	Reason  string       `json:"reason"`
	StepUp  *stepUpProof `json:"step_up,omitempty"`
}

type emergencyLockResource struct {
	Locked   bool       `json:"locked"`
	Reason   string     `json:"reason,omitempty"`
	LockedBy string     `json:"locked_by,omitempty"`
	LockedAt *time.Time `json:"locked_at,omitempty"`
}

type emergencyLockResult struct {
	emergencyLockResource
	SessionsRevoked     int `json:"sessions_revoked"`
	TokensRevoked       int `json:"tokens_revoked"`
	TokenRevokeFailures int `json:"token_revoke_failures"`
	PlatformTokensKept  int `json:"platform_tokens_kept"`
}

// readEmergencyRequest checks the typed confirmation and reason; it writes the 400 itself.
func readEmergencyRequest(w http.ResponseWriter, r *http.Request, confirm string) (emergencyLockRequest, bool) {
	var req emergencyLockRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	req.Reason = strings.TrimSpace(req.Reason)
	switch {
	case req.Confirm != confirm:
		writeCodedError(w, http.StatusBadRequest, "confirmation_required", `type "`+confirm+`" in confirm to continue`)
	case req.Reason == "":
		writeError(w, http.StatusBadRequest, "reason is required")
	case len(req.Reason) > emergencyReasonMax:
		writeError(w, http.StatusBadRequest, "reason is too long")
	default:
		return req, true
	}
	return req, false
}

// handleGetEmergencyLock handles GET /api/v1/security/emergency-lock.
func (rt *Router) handleGetEmergencyLock(w http.ResponseWriter, r *http.Request) {
	s := rt.emergencyLockDB()
	if s == nil {
		writeJSON(w, http.StatusOK, emergencyLockResource{})
		return
	}
	l, err := s.EmergencyLockState(r.Context())
	if err != nil {
		rt.internalError(w, "api: read emergency lock failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toEmergencyLockResource(l))
}

func toEmergencyLockResource(l store.EmergencyLock) emergencyLockResource {
	out := emergencyLockResource{Locked: l.Locked}
	if l.Locked {
		at := l.LockedAt
		out.Reason, out.LockedBy, out.LockedAt = l.Reason, l.LockedBy, &at
	}
	return out
}

// handleEmergencyLock handles POST /api/v1/security/emergency-lock (root, typed confirmation, reason,
// fresh step-up). It freezes deploys first, then ends every other session and every user token. The acting
// session or token and platform-internal tokens stay; no data is deleted.
func (rt *Router) handleEmergencyLock(w http.ResponseWriter, r *http.Request) {
	s := rt.emergencyLockDB()
	if s == nil {
		writeError(w, http.StatusServiceUnavailable, "emergency lock is not available on this store")
		return
	}
	req, ok := readEmergencyRequest(w, r, emergencyLockConfirm)
	if !ok {
		return
	}
	actor, ok := rt.stepUpOwner(w, r, req.StepUp, emergencyLockStepUpApp, "lock this instance", "the emergency lock")
	if !ok {
		return
	}
	ctx := r.Context()
	// Freeze first: a failure here must leave sessions and tokens alone.
	if err := s.SetEmergencyLock(ctx, actor, req.Reason, time.Now()); err != nil {
		rt.internalError(w, "api: set emergency lock failed", err)
		return
	}
	res := emergencyLockResult{}
	res.SessionsRevoked = rt.revokeAllSessionsExceptCaller(ctx, r, actor)
	res.TokensRevoked, res.TokenRevokeFailures, res.PlatformTokensKept = rt.revokeUserTokensExceptCaller(ctx, r)
	l, err := s.EmergencyLockState(ctx)
	if err != nil {
		rt.internalError(w, "api: read emergency lock failed", err)
		return
	}
	res.emergencyLockResource = toEmergencyLockResource(l)
	rt.logger.Warn("api: emergency lock engaged", slog.String("actor", actor), slog.Int("sessions_revoked", res.SessionsRevoked), slog.Int("tokens_revoked", res.TokensRevoked))
	rt.saveActionAudit(ctx, r, auditActionLock, auditActorSession, actor, http.StatusOK, map[string]any{
		"reason": req.Reason, "sessions_revoked": res.SessionsRevoked, "tokens_revoked": res.TokensRevoked,
		"token_revoke_failures": res.TokenRevokeFailures, "platform_tokens_kept": res.PlatformTokensKept,
	})
	writeJSON(w, http.StatusOK, res)
}

// revokeAllSessionsExceptCaller ends every session but the caller's own cookie session and returns the count.
func (rt *Router) revokeAllSessionsExceptCaller(ctx context.Context, r *http.Request, actor string) int {
	users, err := rt.auth.ListUsers(ctx)
	if err != nil {
		rt.logger.Error("api: emergency lock: list users failed", slog.String("error", err.Error()))
		return 0
	}
	keep := currentSessionToken(r)
	n := 0
	for _, u := range users {
		if rt.libSessions != nil {
			if live, lerr := rt.libSessions.ListUserSessions(ctx, u.ID, ""); lerr == nil {
				n += len(live)
				if u.ID == actor && keep != "" && len(live) > 0 {
					n--
				}
			}
		}
		if u.ID == actor && keep != "" {
			rt.sessions.revokeAllExcept(u.ID, keep)
		} else {
			rt.sessions.revokeAll(u.ID)
		}
	}
	return n
}

// revokeUserTokensExceptCaller revokes every live token owned by a user except the calling token.
// Platform tokens stay: the control plane's own components depend on them.
func (rt *Router) revokeUserTokensExceptCaller(ctx context.Context, r *http.Request) (revoked, failed, kept int) {
	all, err := rt.libraryListTokens(ctx, "", true)
	if err != nil {
		rt.logger.Error("api: emergency lock: list tokens failed", slog.String("error", err.Error()))
		return 0, 1, 0
	}
	self := rt.selfTokenID(r)
	for _, t := range all {
		switch {
		case t.ID == self || t.Status == tokenStatusRevoked:
		case isPlatformToken(t) || t.OwnerUserID == "":
			kept++
		default:
			if err := rt.libraryRevokeToken(ctx, t.ID); err != nil && !errors.Is(err, store.ErrAPITokenNotFound) {
				rt.logger.Error("api: emergency lock: revoke token failed", slog.String("token_id", t.ID), slog.String("error", err.Error()))
				failed++
				continue
			}
			revoked++
		}
	}
	return revoked, failed, kept
}

// handleEmergencyUnlock handles POST /api/v1/security/emergency-unlock: root, typed confirmation, reason.
// It lifts only the deploy freeze; revoked sessions and tokens stay revoked.
func (rt *Router) handleEmergencyUnlock(w http.ResponseWriter, r *http.Request) {
	s := rt.emergencyLockDB()
	if s == nil {
		writeError(w, http.StatusServiceUnavailable, "emergency lock is not available on this store")
		return
	}
	req, ok := readEmergencyRequest(w, r, emergencyUnlockConfirm)
	if !ok {
		return
	}
	actor, _ := rt.currentSessionUserID(r)
	actorType := auditActorSession
	if actor == "" {
		actorType, actor = "token", rt.selfTokenID(r)
	}
	was, err := s.ClearEmergencyLock(r.Context(), actor, time.Now())
	if err != nil {
		rt.internalError(w, "api: clear emergency lock failed", err)
		return
	}
	rt.logger.Warn("api: emergency lock lifted", slog.String("actor", actor), slog.Bool("was_locked", was))
	rt.saveActionAudit(r.Context(), r, auditActionUnlock, actorType, actor, http.StatusOK, map[string]any{"reason": req.Reason, "was_locked": was})
	writeJSON(w, http.StatusOK, emergencyLockResource{})
}
