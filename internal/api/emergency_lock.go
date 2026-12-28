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

// emergencyLockedNow reads the lock. An unreadable lock reports locked: every caller is an
// enforcement point, so it must fail closed.
func (rt *Router) emergencyLockedNow(ctx context.Context) bool {
	s := rt.emergencyLockDB()
	if s == nil {
		return false
	}
	l, err := s.EmergencyLockState(ctx)
	if err != nil {
		rt.logger.Error("api: emergency lock unreadable, treating as locked", slog.String("error", err.Error()))
		return true
	}
	return l.Locked
}

// refuseIfEmergencyLocked answers 423 emergency_locked for a deploy-shaped request and reports whether it did.
func (rt *Router) refuseIfEmergencyLocked(w http.ResponseWriter, r *http.Request) bool {
	if !rt.emergencyLockedNow(r.Context()) {
		return false
	}
	writeCodedError(w, http.StatusLocked, errCodeEmergencyLocked, "deploys are locked by an emergency lock; a root user lifts it with the emergency unlock")
	return true
}

// internalTokenKept names the short-lived tokens the control plane mints for itself; a lock must not
// break them. Everything else without an owner (CI exchange tokens, scrape tokens) is revoked.
func internalTokenKept(t tokenResource) bool {
	return t.Name == AIAssistantTokenName || t.Name == stackDriftTokenName || t.Name == iacDriftTokenName || strings.HasPrefix(t.Name, stackSyncActorPrefix)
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
	// Note explains what unlocking does not undo.
	Note string `json:"note,omitempty"`
}

type emergencyLockResult struct {
	emergencyLockResource
	SessionsRevoked       int `json:"sessions_revoked"`
	SessionRevokeFailures int `json:"session_revoke_failures"`
	TokensRevoked         int `json:"tokens_revoked"`
	TokenRevokeFailures   int `json:"token_revoke_failures"`
	InternalTokensKept    int `json:"internal_tokens_kept"`
}

const emergencyUnlockNote = "sessions and tokens ended by the lock stay revoked; pushes refused during the lock are not replayed, push again; deploys queued before the lock run now"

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
// fresh step-up). It freezes deploys first, then ends every other session and every token that is not
// the caller's or one of the control plane's own. The work runs detached from the request so a dropped
// connection cannot stop it half way; any failure is reported with a 207 and in the audit row.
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
	ctx := context.WithoutCancel(r.Context())
	now := time.Now()
	// Freeze first: a failure here must leave sessions and tokens alone.
	if err := s.SetEmergencyLock(ctx, actor, req.Reason, now); err != nil {
		rt.internalError(w, "api: set emergency lock failed", err)
		return
	}
	rt.syncServerLinks(ctx)
	res := emergencyLockResult{emergencyLockResource: emergencyLockResource{Locked: true, Reason: req.Reason, LockedBy: actor, LockedAt: &now}}
	res.SessionsRevoked, res.SessionRevokeFailures = rt.revokeAllSessionsExceptCaller(ctx, r, actor)
	func() {
		rt.agentSignIn.redeemMu.Lock()
		defer rt.agentSignIn.redeemMu.Unlock()
		res.TokensRevoked, res.TokenRevokeFailures, res.InternalTokensKept = rt.revokeUserTokensExceptCaller(ctx, r)
	}()
	status := http.StatusOK
	if res.SessionRevokeFailures > 0 || res.TokenRevokeFailures > 0 {
		status = http.StatusMultiStatus
	}
	rt.logger.Warn("api: emergency lock engaged", slog.String("actor", actor), slog.Int("sessions_revoked", res.SessionsRevoked), slog.Int("tokens_revoked", res.TokensRevoked), slog.Int("failures", res.SessionRevokeFailures+res.TokenRevokeFailures))
	rt.saveActionAudit(ctx, r, auditActionLock, auditActorSession, actor, status, map[string]any{
		"reason": req.Reason, "sessions_revoked": res.SessionsRevoked, "session_revoke_failures": res.SessionRevokeFailures,
		"tokens_revoked": res.TokensRevoked, "token_revoke_failures": res.TokenRevokeFailures, "internal_tokens_kept": res.InternalTokensKept,
	})
	writeJSON(w, status, res)
}

// revokeAllSessionsExceptCaller ends every session but the caller's own cookie session and returns the
// revoked and failed counts. A failure to list users counts as one failure.
func (rt *Router) revokeAllSessionsExceptCaller(ctx context.Context, r *http.Request, actor string) (revoked, failed int) {
	rt.revokeLoginLinks(ctx, "")
	users, err := rt.auth.ListUsers(ctx)
	if err != nil {
		rt.logger.Error("api: emergency lock: list users failed", slog.String("error", err.Error()))
		return 0, 1
	}
	keep := currentSessionToken(r)
	for _, u := range users {
		// First: a code handed out before the lock could otherwise still become a session or token.
		if err := rt.retireLockedOutCodes(ctx, u.ID); err != nil {
			rt.logger.Error("api: emergency lock: retire codes failed", slog.String("user_id", u.ID), slog.String("error", err.Error()))
			failed++
		}
		var live int
		if rt.libSessions != nil {
			list, lerr := rt.libSessions.ListUserSessions(ctx, u.ID, "")
			if lerr != nil {
				failed++
				continue
			}
			live = len(list)
		}
		var rerr error
		switch {
		case u.ID == actor && keep != "":
			rerr = rt.libSessions.RevokeAllExcept(ctx, u.ID, keep)
			live = max(live-1, 0)
		default:
			rerr = rt.sessions.revokeAll(u.ID)
		}
		if rerr != nil {
			rt.logger.Error("api: emergency lock: revoke sessions failed", slog.String("user_id", u.ID), slog.String("error", rerr.Error()))
			failed++
			continue
		}
		revoked += live
	}
	return revoked, failed
}

// retireLockedOutCodes closes userID's pairing codes, session links and collected-later approvals.
func (rt *Router) retireLockedOutCodes(ctx context.Context, userID string) error {
	var errs []error
	if st, ok := rt.apps.(approvedCodeStore); ok {
		_, err := st.RetireApprovedCodes(ctx, userID, time.Now())
		errs = append(errs, err)
	}
	if st, ok := rt.apps.(cliPairingStore); ok {
		_, err := st.RevokeCLIPairingCodes(ctx, userID, time.Now())
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// revokeUserTokensExceptCaller revokes every live token except the calling one and the control plane's
// own short-lived tokens. Node and agent credentials are certificates and join tokens, not API tokens.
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
		case t.OwnerUserID == "" && internalTokenKept(t):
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

// handleEmergencyUnlock handles POST /api/v1/security/emergency-unlock: root, typed confirmation, reason
// and the same step-up as the lock. It lifts the deploy freeze only.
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
	actor, ok := rt.stepUpOwner(w, r, req.StepUp, emergencyLockStepUpApp, "lift the emergency lock", "the emergency unlock")
	if !ok {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	was, err := s.ClearEmergencyLock(ctx, actor, time.Now())
	if err != nil {
		rt.internalError(w, "api: clear emergency lock failed", err)
		return
	}
	rt.syncServerLinks(ctx)
	rt.logger.Warn("api: emergency lock lifted", slog.String("actor", actor), slog.Bool("was_locked", was))
	rt.saveActionAudit(ctx, r, auditActionUnlock, auditActorSession, actor, http.StatusOK, map[string]any{"reason": req.Reason, "was_locked": was})
	writeJSON(w, http.StatusOK, emergencyLockResource{Note: emergencyUnlockNote})
}
