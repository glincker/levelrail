package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// An OAuth-only account has no current password to verify; the live session is the proof.
func (rt *Router) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	userID, ok := rt.sessions.lookup(cookie.Value)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req changePasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if msg := rt.passwordProblem(r.Context(), "new password", req.NewPassword); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	user, err := rt.auth.GetUserByID(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: change password: load user failed", err)
		return
	}
	if user.PasswordHash != nil {
		if err := rt.stepUpAllowed(r, userID); err != nil {
			rt.auditStepUpOutcome(r.Context(), r, userID, auditActionStepUpLocked, http.StatusTooManyRequests)
			writeStepUpError(w, err)
			return
		}
		if err := bcrypt.CompareHashAndPassword([]byte(*user.PasswordHash), []byte(req.CurrentPassword)); err != nil {
			rt.recordStepUp(r, userID, false)
			rt.auditStepUp(r.Context(), r, userID, false)
			writeError(w, http.StatusUnauthorized, "current password is incorrect")
			return
		}
		rt.recordStepUp(r, userID, true)
	}

	newHash, err := hashPassword(req.NewPassword)
	if err != nil {
		rt.internalError(w, "api: change password: hash new password failed", err)
		return
	}
	newHashStr := string(newHash)
	if err := rt.auth.UpdateUserPasswordHash(r.Context(), userID, &newHashStr); err != nil {
		rt.internalError(w, "api: change password: save failed", err)
		return
	}

	rt.sessions.revokeAllExcept(userID, cookie.Value)
	rt.resetSignInTrust(r.Context(), r, userID, "password_changed")
	w.WriteHeader(http.StatusNoContent)
}

type sessionInfoResponse struct {
	Email       string `json:"username"`
	DisplayName string `json:"display_name"`
	HasPassword bool   `json:"has_password"`
	// EmailVerified is true once the address was confirmed, for example by a verified OAuth sign-in.
	EmailVerified bool   `json:"email_verified"`
	ExpiresAt     string `json:"expires_at"`
	// HasAvatar lets the dashboard skip a photo request that would 404; absent when unknown.
	HasAvatar *bool `json:"has_avatar,omitempty"`
	// AvatarVersion goes into the photo URL as ?v=, which makes that URL cacheable for good.
	AvatarVersion string `json:"avatar_version,omitempty"`
}

// Email stays under the 'username' wire key for frontend compatibility.
func (rt *Router) handleGetSession(w http.ResponseWriter, r *http.Request) {
	// A session-link session minted from an API token has no user row; the
	// SPA's sign-in check must still see it as signed in or the cookie
	// looks rejected. Read-only: password and profile routes stay user-only.
	if pinned, ok := rt.currentPinnedSession(r); ok {
		writeJSON(w, http.StatusOK, sessionInfoResponse{
			Email:       pinned.pinnedDisplayName,
			DisplayName: pinned.pinnedDisplayName,
			ExpiresAt:   pinned.expiresAt.UTC().Format(time.RFC3339),
		})
		return
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	sess, ok, err := rt.sessions.resolve(r.Context(), cookie.Value)
	if err != nil {
		rt.sessionUnknown(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	user, err := rt.auth.GetUserByID(r.Context(), sess.userID)
	if err != nil {
		rt.internalError(w, "api: get session: load user failed", err)
		return
	}
	rt.settleDashboardMove(r, user.Abilities)
	hasAvatar, avatarVersion := rt.ownAvatar(r.Context(), sess.userID)
	writeJSON(w, http.StatusOK, sessionInfoResponse{
		Email:         user.Email,
		DisplayName:   user.DisplayName,
		HasPassword:   user.PasswordHash != nil,
		EmailVerified: rt.authEngine.EmailVerified(r.Context(), user.Email),
		ExpiresAt:     sess.expiresAt.UTC().Format(time.RFC3339),
		HasAvatar:     hasAvatar,
		AvatarVersion: avatarVersion,
	})
}

// sessionUnknown answers a lookup that failed, which says nothing about whether the caller is signed in.
func (rt *Router) sessionUnknown(w http.ResponseWriter, err error) {
	rt.logger.Warn("api: session lookup failed", slog.String("error", err.Error()))
	writeError(w, http.StatusServiceUnavailable, "could not verify your session, try again")
}

// handleRevokeOtherSessions handles POST /api/v1/auth/sessions/revoke-others:
// the standalone version of handleChangePassword's own session rotation,
// for ending other sessions without forcing a password change.
func (rt *Router) handleRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	userID, ok := rt.sessions.lookup(cookie.Value)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	rt.sessions.revokeAllExcept(userID, cookie.Value)
	rt.resetSignInTrust(r.Context(), r, userID, "sessions_revoked")
	rt.dropOtherPushSubscriptions(w, r, userID, true)
	w.WriteHeader(http.StatusNoContent)
}
