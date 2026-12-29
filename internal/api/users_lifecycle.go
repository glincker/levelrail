package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const auditActionUserEnabled = "user.enabled"

type passwordChangeRequiredRequest struct {
	Required *bool `json:"required"`
}

// attachAccountStates fills the library's lifecycle flags into a user list.
// A read failure leaves them unset rather than failing the whole list.
func (rt *Router) attachAccountStates(ctx context.Context, users []userResource) {
	if rt.authEngine == nil || len(users) == 0 {
		return
	}
	states, err := rt.authEngine.AccountStates(ctx)
	if err != nil {
		rt.logger.Warn("api: list users: read account states failed", slog.String("error", err.Error()))
		return
	}
	for i := range users {
		st := states[users[i].ID]
		users[i].Disabled, users[i].MustChangePassword = st.Disabled, st.MustChangePassword
	}
}

// handleSetPasswordChangeRequired handles PUT /api/v1/users/{id}/password-change-required.
// Requiring a change ends the user's sessions at once; every sign-in is then
// refused until the user completes a password reset, which clears the flag.
func (rt *Router) handleSetPasswordChangeRequired(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req passwordChangeRequiredRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil || req.Required == nil {
		writeError(w, http.StatusBadRequest, "body must be {\"required\": true|false}")
		return
	}
	if callerID, ok := rt.currentSessionUserID(r); ok && callerID == id {
		writeError(w, http.StatusBadRequest, "cannot require a password change on your own account")
		return
	}
	user, err := rt.auth.GetUserByID(r.Context(), id)
	if errors.Is(err, store.ErrUserNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: password change required: load user failed", err, slog.String("user_id", id))
		return
	}
	if *req.Required && user.PasswordHash == nil {
		writeError(w, http.StatusConflict, "this account has no password to change; it signs in with single sign-on or OAuth")
		return
	}
	if rt.authEngine == nil {
		writeError(w, http.StatusNotImplemented, errSSOUnavailable.Error())
		return
	}
	// Only an emailed reset link ends the requirement, so without one the user would be locked out.
	if *req.Required && (!rt.emailReady(r.Context()) || rt.emailLinkBase(r.Context()) == "" || !strings.Contains(user.Email, "@")) {
		writeCodedError(w, http.StatusConflict, "email_not_configured", fmt.Sprintf(
			"nothing was changed: %q needs an emailed reset link to set a new password, and this server cannot email one to them. "+
				"Set up email and the dashboard address in Settings first, or run \"sudo levelrail recover-admin --username EMAIL\" on the server: it replaces the old password with a temporary one, shown once, that they must change at sign-in",
			user.Email))
		return
	}
	if err := rt.authEngine.SetMustChangePassword(r.Context(), id, *req.Required); err != nil {
		rt.internalError(w, "api: set password change required failed", err, slog.String("user_id", id))
		return
	}
	if *req.Required {
		rt.retireApprovedCodes(r.Context(), id, "password_change_required")
		if err := rt.sessions.revokeAll(id); err != nil {
			rt.internalError(w, "api: set password change required: end sessions failed", err, slog.String("user_id", id))
			return
		}
	}
	res := []userResource{rt.userResourceFor(r.Context(), *user, nil)}
	rt.attachAccountStates(r.Context(), res)
	writeJSON(w, http.StatusOK, res[0])
}

// handleEnableUser lets a disabled account sign in again. It
// only lifts the flag, so tokens, sessions, invites and memberships closed by a finished run stay gone. An account that a
// directory or single sign-on manages is refused, because access is decided there.
func (rt *Router) handleEnableUser(w http.ResponseWriter, r *http.Request) {
	if rt.authEngine == nil {
		writeError(w, http.StatusNotImplemented, errSSOUnavailable.Error())
		return
	}
	ctx := r.Context()
	accountMutationMu.Lock()
	defer accountMutationMu.Unlock()
	user, ok := rt.offboardingTarget(w, r)
	if !ok {
		return
	}
	code, reason, err := rt.enableRefusal(ctx, user.ID)
	if err != nil {
		rt.internalError(w, "api: enable user: read account owner failed", err, slog.String("user_id", user.ID))
		return
	}
	if code != "" {
		writeCodedError(w, http.StatusConflict, code, reason)
		return
	}
	disabled, err := rt.readAccountDisabled(ctx, user.ID)
	if err != nil {
		rt.internalError(w, "api: enable user: read disabled state failed", err, slog.String("user_id", user.ID))
		return
	}
	if disabled {
		if err := rt.enableUser(ctx, r, user.ID); err != nil {
			rt.internalError(w, "api: enable user failed", err, slog.String("user_id", user.ID))
			return
		}
		rt.recordAuthAudit(r, rt.accessActor(r).id, auditActionUserEnabled, http.StatusOK, map[string]string{"target_user_id": user.ID})
	}
	res := []userResource{rt.userResourceFor(ctx, *user, nil)}
	rt.attachAccountStates(ctx, res)
	writeJSON(w, http.StatusOK, res[0])
}

// enableUser closes old access before it lifts the flag: a token, session or remembered device that
// disabling only blocked must not start working again.
func (rt *Router) enableUser(ctx context.Context, r *http.Request, userID string) error {
	if _, err := rt.offboardRevokeTokens(ctx, userID, nil); err != nil {
		return err
	}
	if err := rt.sessions.revokeAll(userID); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	rt.resetSignInTrust(ctx, r, userID, offboardReason)
	return rt.authEngine.EnableUser(ctx, userID)
}

// enableRefusal names who manages the account when that is not this server. An empty code allows enabling.
func (rt *Router) enableRefusal(ctx context.Context, userID string) (code, reason string, err error) {
	db, err := rt.offboardingDB()
	if err != nil {
		return "", "", err
	}
	managed, err := rt.offboardingSCIMManaged(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if !managed {
		// A directory that switched the person off no longer lists them as a member.
		active, err := rt.scimActive(ctx)
		if err != nil {
			return "", "", err
		}
		owned, err := db.OffboardingDirectoryAccount(ctx, userID, auditActionSCIMUserDeactivated, scimBasePath+"/Users/"+userID)
		if err != nil {
			return "", "", err
		}
		managed = active && owned
	}
	if managed {
		return offboardBlockSCIM, "a directory (SCIM) manages this account, activate the person there", nil
	}
	names, err := rt.offboardingRecreatedBy(ctx, userID, db)
	if err != nil {
		return "", "", err
	}
	if len(names) > 0 {
		return offboardBlockSSO, "single sign-on manages this account (" + strings.Join(names, ", ") + "), turn off automatic account creation there first", nil
	}
	return "", "", nil
}
