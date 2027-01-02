package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/mailtemplates"
	"github.com/glincker/levelrail/internal/store"
)

const libMailTimeout = 30 * time.Second

// attachAuthEngine wires the library engine into the router: sessions, user
// sync, tokens, device login, MFA and OAuth. Without a supplied engine it
// builds a default one over the store database.
func (rt *Router) attachAuthEngine(s Store) {
	db, ok := s.(*store.DB)
	if !ok {
		panic("api: the auth engine needs a *store.DB")
	}
	if rt.authEngine == nil {
		cfg := authengine.Config{
			BaseURL:        "http://localhost",
			Directory:      authengine.NewDirectory(db.DB),
			DeviceTokenTTL: DeviceTokenTTL(), DeviceCodeTTL: DeviceCodeTTL(),
			Sessions: authengine.SessionsHooks{Mail: &authengine.MailRelay{}},
		}
		if rt.oauthSecrets != nil {
			kp, err := authengine.LoadOrCreateSAMLKeyPair(context.Background(), rt.oauthSecrets)
			if err != nil {
				panic(fmt.Sprintf("api: load saml keypair: %v", err))
			}
			cfg.SAML = kp
		}
		eng, err := authengine.New(db.DB, cfg)
		if err != nil {
			panic(fmt.Sprintf("api: build auth engine: %v", err))
		}
		rt.authEngine = eng
	}
	eng := rt.authEngine
	rt.libSessions = eng.Sessions()
	rt.authLib = authLibState{tokens: eng, device: eng}
	eng.SetRedeemGate(rt.agentSignIn.redeemMu.RLocker())
	if eng.OAuthEnabled() {
		rt.authLibOAuth = eng
	}
	m, err := authengine.NewMFA(eng, db.DB)
	if err != nil {
		panic(fmt.Sprintf("api: build auth mfa: %v", err))
	}
	rt.mfaLib = &authLibMFA{rt: rt, mfa: m, seam: legacyLoginSeam{rt: rt}}
	rt.sessions.lib = rt.libSessions
	rt.auth = &libSyncedAuth{AuthStore: rt.auth, sess: rt.libSessions, logger: rt.logger}
	if relay := rt.libSessions.Mail(); relay != nil {
		relay.SetSender(rt.sendLibMail)
	}
}

func toLibUser(u store.User) authengine.LegacyUser {
	return authengine.LegacyUser{ID: u.ID, Email: u.Email, DisplayName: u.DisplayName, CreatedAt: u.CreatedAt}
}

// writeLibAuthError maps a library failure onto the legacy status and body.
func (rt *Router) writeLibAuthError(w http.ResponseWriter, context string, err error) {
	var le *authengine.Error
	if !errors.As(err, &le) {
		rt.internalError(w, context, err)
		return
	}
	switch le.Code {
	case authengine.CodeInvalidCredentials:
		writeError(w, http.StatusUnauthorized, "invalid credentials")
	case authengine.CodeRateLimited, authengine.CodeAccountLocked:
		secs := int(le.RetryAfter.Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many failed attempts, try again later")
	case authengine.CodeAccountDisabled:
		writeError(w, http.StatusForbidden, ssoRequiredMessage)
	case authengine.CodeMustChangePassword:
		writeError(w, http.StatusForbidden, passwordChangeRequiredMessage)
	default:
		rt.internalError(w, context, err)
	}
}

// handleLibLogin is handleLogin's library-backed body: same request, same
// responses, with the library owning the throttle, lockout and hash check.
func (rt *Router) handleLibLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}
	token, userID, err := rt.libSessions.Login(r.Context(), authengine.LoginInput{
		Email: req.Email, Password: req.Password, UserAgent: r.UserAgent(), IP: clientIP(r),
	})
	if (err == nil || errors.Is(err, authengine.ErrSecondFactorRequired)) && rt.ssoBlocksLocalSignIn(r.Context(), userID) {
		if token != "" {
			rt.libSessions.Revoke(r.Context(), token)
		}
		writeError(w, http.StatusForbidden, ssoRequiredMessage)
		return
	}
	if errors.Is(err, authengine.ErrSecondFactorRequired) {
		pending, perr := rt.mfaPending.create(userID)
		if perr != nil {
			rt.internalError(w, "api: login: create mfa pending token failed", perr, slog.String("user_id", userID))
			return
		}
		resp := loginResponse{MFARequired: true, MFAToken: pending}
		if since, serr := rt.libSessions.AuthenticatorSince(r.Context(), userID); serr != nil {
			rt.logger.Warn("api: login: read two-factor date failed", slog.String("user_id", userID), slog.Any("error", serr))
		} else if !since.IsZero() {
			resp.MFAEnabledAt = &since
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if err != nil {
		if authengine.IsCode(err, authengine.CodeInvalidCredentials) {
			rt.recordFailedPassword(r, req.Email)
		}
		rt.writeLibAuthError(w, "api: login: library sign-in failed", err)
		return
	}
	user, err := rt.auth.GetUserByID(r.Context(), userID)
	if err != nil {
		rt.libSessions.Revoke(r.Context(), token)
		rt.internalError(w, "api: login: load user failed", err, slog.String("user_id", userID))
		return
	}
	if rt.pauseForDeviceApproval(w, r, *user, token, signInMethodPassword) {
		return
	}
	rt.finishLibSession(w, r, *user, token)
	out := signedInResponse(*user)
	out.PasskeyOffer = !user.PasswordChangeDue && rt.newDeviceApproval && rt.approvalRequiredFor(r.Context(), user.ID, signInMethodPasskey)
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) finishLibSession(w http.ResponseWriter, r *http.Request, user store.User, token string) {
	if err := rt.auth.UpdateUserLastLogin(r.Context(), user.ID, time.Now()); err != nil {
		rt.logger.Warn("api: update last_login_at failed", slog.String("error", err.Error()), slog.String("user_id", user.ID))
	}
	setSessionCookie(w, r, token, rt.startSessionClock(w, r, user.ID, token))
	rt.noticeSignIn(r, user, token)
	rt.recordAccountEvent(context.WithoutCancel(r.Context()), r, user.ID, accountEventSignIn, http.StatusOK)
}

// establishLibSession is establishSession's library-backed body.
func (rt *Router) establishLibSession(w http.ResponseWriter, r *http.Request, user store.User) error {
	token, err := rt.libSessions.IssueSession(r.Context(), toLibUser(user), r.UserAgent(), clientIP(r))
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	linkID := loginLinkFrom(r.Context())
	if linkID != "" {
		sid, ok := rt.libSessions.SessionIDFor(r.Context(), token)
		if !ok {
			rt.libSessions.Revoke(r.Context(), token)
			return errors.New("create session: link session has no id")
		}
		// Fail closed: an unmarked link session could mint further links.
		if err := rt.loginLinks.SetLoginLinkSession(r.Context(), linkID, sid); err != nil {
			rt.libSessions.Revoke(r.Context(), token)
			return fmt.Errorf("create session: %w", err)
		}
	}
	rt.finishLibSession(w, r, user, token)
	if linkID != "" {
		rt.endMintingSession(r, user, linkID)
	}
	return nil
}

// The library refuses plain usernames, so those are created by the platform store behind the same setup token.
func (rt *Router) libRegister(w http.ResponseWriter, r *http.Request, req registerRequest) {
	ctx := r.Context()
	hash, err := hashPassword(req.Password)
	if err != nil {
		rt.internalError(w, "api: register: hash password failed", err)
		return
	}
	id, err := randomOpaqueID("user_")
	if err != nil {
		rt.internalError(w, "api: register: generate user id failed", err)
		return
	}
	hashStr := string(hash)
	user := store.User{
		ID: id, Email: req.Email, DisplayName: req.Email, PasswordHash: &hashStr,
		Abilities: []string{AbilityRoot}, IsFirstUser: true, CreatedAt: time.Now(),
	}

	token, engineID, err := rt.libSessions.Register(ctx, authengine.RegisterInput{
		Email: req.Email, Password: req.Password, UserAgent: r.UserAgent(), IP: clientIP(r),
	})
	viaLibrary := err == nil
	switch {
	case errors.Is(err, authengine.ErrNotAnAddress):
	case err != nil:
		rt.writeLibRegisterError(w, err)
		return
	}

	saveCtx := ctx
	if viaLibrary {
		saveCtx = withoutLibSync(ctx)
	}
	createErr := rt.auth.CreateUser(saveCtx, user)
	if createErr == nil && viaLibrary {
		createErr = rt.libSessions.LinkUser(ctx, user.ID, engineID)
	}
	if createErr != nil {
		if viaLibrary {
			_ = rt.libSessions.DeleteUser(ctx, engineID)
		}
		if errors.Is(createErr, store.ErrFirstUserExists) || errors.Is(createErr, store.ErrUserEmailExists) {
			writeError(w, http.StatusConflict, "an account already exists; sign in instead")
			return
		}
		rt.internalError(w, "api: register: save user failed", createErr)
		return
	}
	if !viaLibrary {
		if token, err = rt.libSessions.IssueSession(ctx, toLibUser(user), r.UserAgent(), clientIP(r)); err != nil {
			rt.internalError(w, "api: register: issue session failed", err)
			return
		}
	}
	if err := removeSetupToken(rt.dataDir); err != nil {
		rt.logger.Warn("api: register: remove setup token failed", slog.String("error", err.Error()))
	}
	// Best effort: without it the first login simply falls back to normal approval.
	if sid, ok := rt.libSessions.SessionIDFor(ctx, token); ok {
		if err := rt.auth.SetUserSetupSession(ctx, user.ID, sid, clientIP(r)); err != nil {
			rt.logger.Warn("api: register: record setup session failed", slog.String("error", err.Error()))
		}
	}
	rt.finishLibSession(w, r, user, token)
	writeJSON(w, http.StatusCreated, loginResponse{Email: user.Email, DisplayName: user.DisplayName})
}

func (rt *Router) writeLibRegisterError(w http.ResponseWriter, err error) {
	var le *authengine.Error
	if !errors.As(err, &le) {
		rt.internalError(w, "api: register: library sign-up failed", err)
		return
	}
	switch le.Code {
	case authengine.CodeWeakPassword:
		writeError(w, http.StatusBadRequest, rt.passwordPolicyNow(context.Background()).Check("password", ""))
	case authengine.CodeEmailTaken, authengine.CodeSignupClosed:
		writeError(w, http.StatusConflict, "an account already exists; sign in instead")
	case authengine.CodeSetupTokenInvalid:
		writeError(w, http.StatusForbidden, "a valid setup token is required; print it on the server with the setup-token subcommand")
	case authengine.CodeRateLimited, authengine.CodeAccountLocked:
		rt.writeLibAuthError(w, "api: register: throttled", err)
	default:
		rt.internalError(w, "api: register: library sign-up failed", err)
	}
}

// requestLibPasswordReset runs detached after the forgot-password response,
// so timing never reveals whether the address matched an account.
func (rt *Router) requestLibPasswordReset(email, ip string) {
	ctx, cancel := context.WithTimeout(context.Background(), libMailTimeout)
	defer cancel()
	defer func() {
		if rec := recover(); rec != nil {
			rt.logger.Error("api: forgot password: reset request panicked", slog.Any("panic", rec))
		}
	}()
	if rt.emailSender == nil {
		rt.logger.Warn("api: forgot password: no email capability configured on this control plane")
		return
	}
	if err := rt.libSessions.RequestReset(ctx, email, ip); err != nil {
		rt.logger.Warn("api: forgot password: library reset request failed", slog.String("error", err.Error()))
	}
}

// sendLibMail turns a library password reset email into the platform's own
// message and link; any other library mail is dropped.
func (rt *Router) sendLibMail(ctx context.Context, to, _, body string) error {
	token, ok := authengine.ResetTokenFromMail(body)
	if !ok || rt.emailSender == nil {
		return nil
	}
	return rt.sendMailEvent(ctx, mailtemplates.EventPasswordReset, to, map[string]string{
		"reset_link": rt.passwordResetURL(ctx, token), "expires_in": fmt.Sprintf("%d minutes", int(passwordResetTokenTTL.Minutes())),
	})
}

// resetLibPassword is handleResetPassword's library-backed body.
func (rt *Router) resetLibPassword(w http.ResponseWriter, r *http.Request, req resetPasswordRequest) {
	owner, before, err := rt.libSessions.ResetPassword(r.Context(), req.Token, req.NewPassword, clientIP(r))
	if err != nil {
		var le *authengine.Error
		switch {
		case errors.As(err, &le) && le.Code == authengine.CodeRateLimited:
			rt.writeLibAuthError(w, "api: reset password: throttled", err)
		case errors.As(err, &le) && le.Status >= 400 && le.Status < 500:
			writeError(w, http.StatusBadRequest, errInvalidOrExpiredResetToken.Error())
		default:
			rt.internalError(w, "api: reset password: library reset failed", err)
		}
		return
	}
	if owner == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// The link is spent, so a dropped connection must not stop the rest.
	ctx := context.WithoutCancel(r.Context())
	// Sessions end first, so a failure here keeps a forced change due.
	if err := rt.sessions.revokeAll(owner); err != nil {
		rt.internalError(w, "api: reset password: end sessions failed", err)
		return
	}
	hash, err := hashPassword(req.NewPassword)
	if err != nil {
		rt.internalError(w, "api: reset password: hash new password failed", err)
		return
	}
	user, err := rt.auth.GetUserByID(ctx, owner)
	if err != nil {
		rt.internalError(w, "api: reset password: load user failed", err)
		return
	}
	// Choosing the temporary password again is no change, so the account still owes one.
	if !user.PasswordChangeDue || user.PasswordHash == nil || bcrypt.CompareHashAndPassword([]byte(*user.PasswordHash), []byte(req.NewPassword)) != nil {
		err := rt.auth.ReplaceUserPassword(withoutLibSync(ctx), owner, before, string(hash))
		if errors.Is(err, store.ErrUserPasswordChanged) {
			rt.undoLibReset(ctx, w, owner)
			return
		}
		if err != nil {
			rt.internalError(w, "api: reset password: save failed", err)
			return
		}
	}
	rt.resetSignInTrust(ctx, r, owner, "password_reset")
	// Last, for a session the old password, a code or a link opened since the first time.
	if err := rt.sessions.revokeAll(owner); err != nil {
		rt.logger.Error("api: reset password: end late sessions failed", slog.String("user_id", owner), slog.String("error", err.Error()))
	}
	rt.mailOwnAccountChange(r, owner, accountEventPasswordChanged)
	w.WriteHeader(http.StatusNoContent)
}

// undoLibReset answers a reset that lost to a newer password change, such as a recovery on the server:
// the library already took the reset's password, so the newer one is put back and what the lost one
// opened is ended.
func (rt *Router) undoLibReset(ctx context.Context, w http.ResponseWriter, owner string) {
	if _, err := rt.libSessions.SyncPassword(ctx, owner); err != nil {
		rt.internalError(w, "api: reset password: restore newer password failed", err)
		return
	}
	if err := rt.sessions.revokeAll(owner); err != nil {
		rt.internalError(w, "api: reset password: end sessions failed", err)
		return
	}
	writeError(w, http.StatusConflict, msgPasswordChangedMeanwhile)
}

// mintLibSessionLink mints a library session link for a user principal.
func (rt *Router) mintLibSessionLink(w http.ResponseWriter, r *http.Request, userID string) {
	user, err := rt.auth.GetUserByID(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: mint session link: load user failed", err, slog.String("user_id", userID))
		return
	}
	token, err := rt.libSessions.MintLink(r.Context(), toLibUser(*user))
	if err != nil {
		rt.internalError(w, "api: mint session link: library mint failed", err, slog.String("user_id", userID))
		return
	}
	writeJSON(w, http.StatusCreated, mintSessionLinkResponse{Token: token, URL: rt.sessionLinkURL(r, token)})
}

// consumeLibSessionLink exchanges a library session link for a session, reporting success.
func (rt *Router) consumeLibSessionLink(w http.ResponseWriter, r *http.Request, link string) bool {
	token, userID, ok, err := rt.libSessions.ConsumeLink(r.Context(), link, r.UserAgent(), clientIP(r))
	if err != nil {
		rt.internalError(w, "api: consume session link: library consume failed", err)
		return false
	}
	if !ok {
		writeError(w, http.StatusBadRequest, errInvalidOrExpiredSessionLink.Error())
		return false
	}
	user, err := rt.auth.GetUserByID(r.Context(), userID)
	if err != nil {
		rt.libSessions.Revoke(r.Context(), token)
		writeError(w, http.StatusBadRequest, errInvalidOrExpiredSessionLink.Error())
		return false
	}
	rt.finishLibSession(w, withoutRemember(withSignInNoticeSuppressed(r)), *user, token)
	writeJSON(w, http.StatusOK, signedInResponse(*user))
	return true
}

// watchLibSession cancels a stream the moment its library session stops
// validating. The returned stop is always safe to call.
func (rt *Router) watchLibSession(r *http.Request, revoked func()) (stop func()) {
	if rt.libSessions == nil {
		return func() {}
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return func() {}
	}
	info, ok := rt.libSessions.Lookup(r.Context(), c.Value)
	if !ok {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	go func() {
		live := time.NewTicker(authengine.StreamWatchInterval())
		defer live.Stop()
		limits := time.NewTicker(accessPolicyTouchEvery)
		defer limits.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-live.C:
				if _, ok := rt.liveSessionUser(ctx, info.SessionID); !ok && ctx.Err() == nil {
					revoked()
					return
				}
			case <-limits.C:
				// The library only knows its own expiry, not a limit lowered since sign-in.
				if rt.sessionPastLimits(ctx, info.LegacyUserID, info.SessionID) {
					revoked()
					return
				}
			}
		}
	}()
	return cancel
}
