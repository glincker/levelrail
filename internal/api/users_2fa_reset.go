package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

const (
	userTwoFactorResetStepUpApp  = "user-2fa-reset:" // plus the target user id
	accountEvent2FAResetByAdmin  = "account.2fa_reset_by_admin"
	userTwoFactorResetRevokeNote = "totp_admin_reset"
)

type userTwoFactorResetRequest struct {
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

// handleResetUserTwoFactor removes another user's authenticator after a fresh
// step-up by the caller, and ends everything signed in as that user.
func (rt *Router) handleResetUserTwoFactor(w http.ResponseWriter, r *http.Request) {
	// ref: 6961b7b51a11
	id := r.PathValue("id")
	var req userTwoFactorResetRequest
	if err := decodeJSONBodyLimit(r, &req, stepUpBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, msgInvalidBody)
		return
	}
	if rt.mfaLib == nil {
		writeError(w, http.StatusNotImplemented, msgTwoFactorOff)
		return
	}
	if callerID, ok := rt.currentSessionUserID(r); ok && callerID == id {
		writeError(w, http.StatusBadRequest, "cannot reset two-factor authentication on your own account")
		return
	}
	actorID, ok := rt.stepUpOwner(w, r, req.StepUp, userTwoFactorResetStepUpApp+id, "reset another user's two-factor authentication", "resetting two-factor authentication")
	if !ok {
		return
	}
	if actorID == id {
		writeError(w, http.StatusBadRequest, "cannot reset two-factor authentication on your own account")
		return
	}
	_, err := rt.auth.GetUserByID(r.Context(), id)
	if errors.Is(err, store.ErrUserNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: reset user 2fa: load user failed", err, slog.String("user_id", id))
		return
	}
	st, err := rt.mfaLib.mfa.TOTPStatus(r.Context(), id)
	if errors.Is(err, authengine.ErrNotMapped) || (err == nil && !st.Enabled) {
		writeError(w, http.StatusConflict, "two-factor authentication is not enabled for this user")
		return
	}
	if err != nil {
		rt.internalError(w, "api: reset user 2fa: status failed", err, slog.String("user_id", id))
		return
	}
	if err := rt.mfaLib.mfa.AdminReset(r.Context(), id); err != nil {
		rt.internalError(w, "api: reset user 2fa failed", err, slog.String("user_id", id))
		return
	}
	rt.retireApprovedCodes(r.Context(), id, userTwoFactorResetRevokeNote)
	if err := rt.sessions.revokeAll(id); err != nil {
		rt.internalError(w, "api: reset user 2fa: end sessions failed", err, slog.String("user_id", id))
		return
	}
	rt.revokeTrustedDevices(r.Context(), r, anonymousSignIn(id), id, userTwoFactorResetRevokeNote)
	rt.retireSignInRequests(r.Context(), r, id, userTwoFactorResetRevokeNote)
	rt.revokeSignInApproveTokens(r.Context(), r, id, userTwoFactorResetRevokeNote)
	rt.recordAuthAudit(r, actorID, accountEvent2FAResetByAdmin, http.StatusNoContent, map[string]string{"target_user_id": id})
	rt.mailAccountChange(r.Context(), id, accountEvent2FAResetByAdmin)
	w.WriteHeader(http.StatusNoContent)
}
