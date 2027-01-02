package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envLinkRecentSignIn     = "APP_LINK_RECENT_SIGN_IN"
	defaultLinkRecentSignIn = 5 * time.Minute
	maxLinkRecentSignIn     = 15 * time.Minute

	linkStepUpApp            = "linked-accounts"
	codeRecentSignInRequired = "recent_sign_in_required"
	linkAccountsPath         = "/settings/account"
	// samlLinkPrefix marks a SAML connection in the provider position of the link routes.
	samlLinkPrefix = "saml:"
)

// accountCanStepUp reports whether the account holds a password or passkey to prove itself with.
func (rt *Router) accountCanStepUp(ctx context.Context, userID string) (bool, error) {
	// ref: abcae76b54ed
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		return false, err
	}
	if user.PasswordHash != nil && *user.PasswordHash != "" {
		return true, nil
	}
	keys, err := rt.accountPasskeys(ctx, userID)
	return len(keys) > 0, err
}

// recentProviderSignIn is true only for a session a provider sign-in opened
// moments ago. Login links and token-made sessions record no method.
func (rt *Router) recentProviderSignIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || rt.accessPolicy == nil || rt.libSessions == nil {
		return false
	}
	sid, ok := rt.libSessions.SessionIDFor(r.Context(), c.Value)
	if !ok {
		return false
	}
	act, err := rt.accessPolicy.GetSessionActivity(r.Context(), sid)
	if err != nil {
		rt.logger.Warn("api: link proof: session activity unavailable", slog.String("error", err.Error()))
		return false
	}
	if act.Method != signInMethodOAuth && act.Method != signInMethodSAML {
		return false
	}
	return time.Since(act.CreatedAt) <= positiveEnvDuration(envLinkRecentSignIn, defaultLinkRecentSignIn, maxLinkRecentSignIn)
}

// requireLinkProof asks for a single-use step-up (or inline password), and
// only an account with nothing to step up with may rely on a fresh sign-in.
func (rt *Router) requireLinkProof(w http.ResponseWriter, r *http.Request, userID string, viaSession bool, proof *stepUpProof, doing string) bool {
	stepUp, err := rt.accountCanStepUp(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: link proof: read proofs failed", err)
		return false
	}
	if stepUp {
		return rt.stepUpOwnerOnce(w, r, proof, linkStepUpApp, doing, "changing sign-in methods")
	}
	if viaSession && rt.recentProviderSignIn(r) {
		return true
	}
	writeCodedError(w, http.StatusForbidden, codeRecentSignInRequired, "sign out and in again, then "+doing)
	return false
}

type linkStartResponse struct {
	AuthorizeURL string `json:"authorize_url"`
}

// handleOAuthLinkBegin starts linking a sign-in provider to the caller's account.
// It is the only way to start a link: user and session are captured server-side.
func (rt *Router) handleOAuthLinkBegin(w http.ResponseWriter, r *http.Request) {
	userID, ok := rt.accountSessionCaller(w, r)
	if !ok {
		return
	}
	session, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, msgAuthRequired)
		return
	}
	provider := r.PathValue("provider")
	if connID, ok := strings.CutPrefix(provider, samlLinkPrefix); ok {
		rt.beginSAMLLink(w, r, userID, session.Value, connID)
		return
	}
	if !isValidOAuthProvider(provider) {
		writeError(w, http.StatusNotFound, "unknown oauth provider")
		return
	}
	if !canLinkOAuthProvider(provider) {
		writeError(w, http.StatusBadRequest, "this provider cannot be linked to an existing account")
		return
	}
	if rt.oauthSettings == nil || rt.oauthSecrets == nil || rt.oauthIdentities == nil {
		writeError(w, http.StatusNotImplemented, "oauth sign-in is not configured")
		return
	}
	var proof stepUpProof
	if err := decodeJSONBody(r, &proof); err != nil {
		writeError(w, http.StatusBadRequest, msgInvalidBody)
		return
	}
	settings, err := rt.oauthSettings.GetOAuthProviderSettings(r.Context(), provider)
	if err != nil {
		rt.internalError(w, "api: oauth link start: load settings failed", err, slog.String("provider", provider))
		return
	}
	if !settings.Enabled {
		writeError(w, http.StatusBadRequest, "this provider is not enabled")
		return
	}
	clientSecret, err := rt.oauthSecrets.Resolve(r.Context(), store.OAuthProviderSecretsKey(provider), store.OAuthProviderSecretEnvKey)
	if err != nil {
		rt.internalError(w, "api: oauth link start: resolve client secret failed", err, slog.String("provider", provider))
		return
	}
	redirectURL, err := rt.oauthRedirectURL(r, provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, authengine.ErrOAuthRedirectUnavailable.Error())
		return
	}
	client, err := rt.oauthClientFactory(provider, settings, clientSecret, redirectURL)
	if err != nil {
		rt.internalError(w, "api: oauth link start: build client failed", err, slog.String("provider", provider))
		return
	}
	// Last, so a configuration error never spends the single-use grant.
	if !rt.requireLinkProof(w, r, userID, true, &proof, "link a sign-in provider") {
		return
	}
	nonce, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: oauth link start: generate nonce failed", err)
		return
	}
	verifier := oauth2.GenerateVerifier()
	sid, ok := rt.sessionIDOf(session.Value)
	if !ok {
		writeError(w, http.StatusUnauthorized, "your sign-in ended, sign in again")
		return
	}
	state, err := rt.oauthState.create(provider, oauthPurposeLink, userID, sid, nonce, verifier)
	if err != nil {
		rt.internalError(w, "api: oauth link start: generate state failed", err)
		return
	}
	setOAuthBindingCookie(w, r, nonce, oauthStateTTL)
	writeJSON(w, http.StatusOK, linkStartResponse{AuthorizeURL: client.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))})
}

// linkStillAllowed re-reads the session and account, since either can change
// while the provider answers. Anything unreadable refuses.
func (rt *Router) linkStillAllowed(ctx context.Context, token, userID string) bool {
	info, live, err := rt.libSessions.Resolve(ctx, token)
	if err != nil {
		rt.logger.Error("api: oauth link callback: re-check session failed", slog.String("error", err.Error()))
		return false
	}
	if !live || info.LegacyUserID != userID || info.PasswordChangeDue {
		return false
	}
	due, err := rt.mustChangePassword(ctx, userID)
	if err != nil {
		rt.logger.Error("api: oauth link callback: re-check account failed", slog.String("error", err.Error()))
		return false
	}
	return !due
}

// linkCallback finishes a link for the same live session that started it. It
// never issues a session, and every failure is a redirect.
func (rt *Router) linkCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	provider := r.PathValue("provider")
	st, live := rt.oauthState.consume(q.Get("state"))
	userID, signedIn := rt.currentSessionUserID(r)
	cookie, cookieErr := r.Cookie(oauthBindingCookieName)
	setOAuthBindingCookie(w, r, "", 0)

	fail := func(code string) {
		if !signedIn {
			redirectOAuthError(w, r, code)
			return
		}
		detail := code
		if isValidOAuthProvider(provider) || strings.HasPrefix(provider, samlLinkPrefix) {
			detail = provider + ": " + code
		}
		rt.recordAccountActionDetail(r, userID, true, accountEventProviderLinkRefused, http.StatusFound, detail)
		http.Redirect(w, r, linkAccountsPath+"?"+url.Values{"link_error": {code}}.Encode(), http.StatusFound)
	}

	switch {
	case !live || st.purpose != oauthPurposeLink || st.provider != provider:
		fail("invalid_state")
		return
	case cookieErr != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(st.nonce)) != 1:
		fail("invalid_state")
		return
	}
	session, err := r.Cookie(sessionCookieName)
	if !signedIn || err != nil || userID != st.linkUserID {
		fail("invalid_state")
		return
	}
	if sid, ok := rt.sessionIDOf(session.Value); !ok || sid != st.sessionID {
		fail("invalid_state")
		return
	}
	ctx := r.Context()
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		rt.logger.Error("api: oauth link callback: load user failed", slog.String("error", err.Error()))
		fail("internal_error")
		return
	}
	if due, err := rt.mustChangePassword(ctx, userID); err != nil || due || user.PasswordChangeDue || rt.accountDisabled(ctx, userID) {
		fail("account_blocked")
		return
	}
	if connID, ok := strings.CutPrefix(provider, samlLinkPrefix); ok {
		// The ACS handler stored the verified NameID where an OAuth flow keeps its verifier.
		rt.finishSAMLLink(w, r, *user, connID, st.verifier, session.Value, fail)
		return
	}
	switch {
	case q.Get("error") != "":
		fail("provider_denied")
		return
	case q.Get("code") == "":
		fail("invalid_request")
		return
	case rt.oauthSettings == nil || rt.oauthSecrets == nil || rt.oauthIdentities == nil:
		fail("not_configured")
		return
	}

	info, settings, code := rt.linkIdentityFromProvider(r, provider, q.Get("code"), st.verifier)
	if code != "" {
		fail(code)
		return
	}
	if !emailDomainAllowed(info.Email, settings.SSOPolicy.AllowedDomains) {
		fail("domain_not_allowed")
		return
	}
	identityID, err := randomOpaqueID("oid_")
	if err != nil {
		fail("internal_error")
		return
	}
	label := info.Email
	if label == "" {
		label = info.DisplayName
	}

	accountMutationMu.Lock()
	if !rt.linkStillAllowed(ctx, session.Value, userID) {
		accountMutationMu.Unlock()
		fail("account_blocked")
		return
	}
	err = rt.linkIdentity(ctx, store.OAuthIdentity{
		ID: identityID, UserID: userID, Provider: provider, ProviderUserID: info.ProviderUserID,
		AccountLabel: label, CreatedAt: time.Now(),
	})
	accountMutationMu.Unlock()
	if errors.Is(err, store.ErrOAuthIdentityAlreadyLinked) {
		fail("already_linked")
		return
	}
	if err != nil {
		rt.logger.Error("api: oauth link callback: save identity failed", slog.String("provider", provider), slog.String("error", err.Error()))
		fail("internal_error")
		return
	}
	rt.recordAccountActionDetail(r, userID, true, accountEventProviderLinked, http.StatusFound, provider)
	rt.mailOwnAccountChange(r, userID, accountEventProviderLinked)
	http.Redirect(w, r, linkAccountsPath+"?"+url.Values{"linked": {provider}}.Encode(), http.StatusFound)
}

// linkIdentityFromProvider exchanges the code and applies the provider's tenant
// rule. A non-empty last result is the error code to show.
func (rt *Router) linkIdentityFromProvider(r *http.Request, provider, code, verifier string) (oauthUserInfo, store.OAuthProviderSettings, string) {
	ctx := r.Context()
	none := func(c string, err error) (oauthUserInfo, store.OAuthProviderSettings, string) {
		if err != nil {
			rt.logger.Warn("api: oauth link callback failed", slog.String("provider", provider), slog.String("code", c), slog.String("error", err.Error()))
		}
		return oauthUserInfo{}, store.OAuthProviderSettings{}, c
	}
	settings, err := rt.oauthSettings.GetOAuthProviderSettings(ctx, provider)
	if err != nil {
		return none("internal_error", err)
	}
	if !settings.Enabled {
		return none("provider_disabled", nil)
	}
	clientSecret, err := rt.oauthSecrets.Resolve(ctx, store.OAuthProviderSecretsKey(provider), store.OAuthProviderSecretEnvKey)
	if err != nil {
		return none("internal_error", err)
	}
	redirectURL, err := rt.oauthRedirectURL(r, provider)
	if err != nil {
		return none("not_configured", err)
	}
	client, err := rt.oauthClientFactory(provider, settings, clientSecret, redirectURL)
	if err != nil {
		return none("internal_error", err)
	}
	token, err := client.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return none("exchange_failed", err)
	}
	if provider == store.OAuthProviderMicrosoft && settings.TenantID != "" &&
		!authengine.TenantMatches(settings.TenantID, token.AccessToken) {
		return none("domain_not_allowed", nil)
	}
	info, err := client.FetchUserInfo(ctx, token)
	if err != nil || info.ProviderUserID == "" {
		return none("userinfo_failed", err)
	}
	return info, settings, ""
}

// samlLinkConnection loads a connection a SAML link can use right now.
func (rt *Router) samlLinkConnection(ctx context.Context, connID string) (store.SSOConnection, bool, error) {
	if !experimental.Enabled(experimental.SAMLSCIM) || rt.sso == nil || rt.authEngine == nil || !rt.authEngine.SAMLEnabled() {
		return store.SSOConnection{}, false, nil
	}
	c, err := rt.sso.GetSSOConnection(ctx, connID)
	if errors.Is(err, store.ErrSSOConnectionNotFound) {
		return store.SSOConnection{}, false, nil
	}
	return c, err == nil && samlUsable(c), err
}

// beginSAMLLink sends the caller's browser to the IdP with a single-use request bound to this session.
func (rt *Router) beginSAMLLink(w http.ResponseWriter, r *http.Request, userID, sessionToken, connID string) {
	ctx := r.Context()
	c, usable, err := rt.samlLinkConnection(ctx, connID)
	if err != nil {
		rt.internalError(w, "api: saml link start: load connection failed", err)
		return
	}
	if !usable {
		writeError(w, http.StatusBadRequest, "this provider is not enabled")
		return
	}
	if !requestIsHTTPS(r) {
		writeError(w, http.StatusBadRequest, errSAMLNeedsHTTPS.Error())
		return
	}
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		rt.internalError(w, "api: saml link start: load user failed", err)
		return
	}
	if slices.Contains(user.Abilities, AbilityRoot) {
		writeCodedError(w, http.StatusForbidden, samlErrRootLink, "root accounts keep password or passkey sign-in and cannot link SAML")
		return
	}
	var proof stepUpProof
	if err := decodeJSONBody(r, &proof); err != nil {
		writeError(w, http.StatusBadRequest, msgInvalidBody)
		return
	}
	if err := rt.syncSAMLEndpoints(ctx, c); err != nil {
		rt.internalError(w, "api: saml link start: sync endpoints failed", err)
		return
	}
	// Last, so a configuration error never spends the single-use grant.
	if !rt.requireLinkProof(w, r, userID, true, &proof, "link a sign-in provider") {
		return
	}
	redirect, requestID, err := rt.authEngine.BeginSAMLLogin(ctx, c.LibraryID)
	if err != nil {
		rt.internalError(w, "api: saml link start: begin failed", err)
		return
	}
	secret, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: saml link start: generate secret failed", err)
		return
	}
	nonce, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: saml link start: generate nonce failed", err)
		return
	}
	sid, ok := rt.sessionIDOf(sessionToken)
	if !ok {
		writeError(w, http.StatusUnauthorized, "your sign-in ended, sign in again")
		return
	}
	now := time.Now()
	if !rt.samlFlows.put(hashToken(secret), samlFlow{
		connectionID: c.ID, requestID: requestID, linkUserID: userID,
		sessionID: sid, nonce: nonce, expires: now.Add(samlRequestTTL),
	}, now) {
		writeError(w, http.StatusTooManyRequests, "too many sign-in attempts, try again shortly")
		return
	}
	setSAMLFlowCookie(w, c.ID, secret, int(samlRequestTTL/time.Second))
	setOAuthBindingCookie(w, r, nonce, oauthStateTTL)
	writeJSON(w, http.StatusOK, linkStartResponse{AuthorizeURL: redirect})
}

// acceptSAMLLink verifies the IdP's answer. The cross-site POST carries no session cookie,
// so it hands a single-use state to the callback, which checks the session before linking.
func (rt *Router) acceptSAMLLink(w http.ResponseWriter, r *http.Request, c store.SSOConnection, flow samlFlow, samlResponse string) {
	fail := func(code, detail string) {
		rt.logger.Warn("api: saml link refused", slog.String("connection_id", c.ID), slog.String("code", code), slog.String("detail", detail))
		http.Redirect(w, r, linkAccountsPath+"?"+url.Values{"link_error": {code}}.Encode(), http.StatusSeeOther)
	}
	ident, err := rt.authEngine.VerifySAMLResponse(r.Context(), c.LibraryID, samlResponse, flow.requestID)
	if err != nil {
		fail(samlErrInvalid, err.Error())
		return
	}
	if !emailDomainAllowed(ident.Email, c.AllowedDomains) {
		fail(samlErrDomain, "email domain not allowed")
		return
	}
	provider := samlLinkPrefix + c.ID
	state, err := rt.oauthState.create(provider, oauthPurposeLink, flow.linkUserID, flow.sessionID, flow.nonce, ident.NameID)
	if err != nil {
		fail(samlErrInternal, err.Error())
		return
	}
	http.Redirect(w, r, "/api/v1/auth/oauth/"+url.PathEscape(provider)+"/callback?"+url.Values{"state": {state}}.Encode(), http.StatusSeeOther)
}

// linkSAML attaches a verified or admin-supplied NameID to a platform account.
func (rt *Router) linkSAML(ctx context.Context, user store.User, libraryConnID, nameID string) error {
	engineID, err := rt.libSessions.SyncUser(ctx, toLibUser(user))
	if err != nil {
		return err
	}
	return rt.authEngine.LinkSAMLIdentity(ctx, engineID, libraryConnID, nameID)
}

func (rt *Router) finishSAMLLink(w http.ResponseWriter, r *http.Request, user store.User, connID, nameID, sessionToken string, fail func(string)) {
	ctx := r.Context()
	c, usable, err := rt.samlLinkConnection(ctx, connID)
	switch {
	case err != nil:
		rt.logger.Error("api: saml link: load connection failed", slog.String("error", err.Error()))
		fail("internal_error")
		return
	case !usable:
		fail("provider_disabled")
		return
	case slices.Contains(user.Abilities, AbilityRoot):
		fail(samlErrRootLink)
		return
	}
	accountMutationMu.Lock()
	if !rt.linkStillAllowed(ctx, sessionToken, user.ID) {
		accountMutationMu.Unlock()
		fail("account_blocked")
		return
	}
	err = rt.linkSAML(ctx, user, c.LibraryID, nameID)
	accountMutationMu.Unlock()
	if errors.Is(err, store.ErrOAuthIdentityAlreadyLinked) {
		fail("already_linked")
		return
	}
	if err != nil {
		rt.logger.Error("api: saml link: save identity failed", slog.String("connection_id", c.ID), slog.String("error", err.Error()))
		fail("internal_error")
		return
	}
	provider := samlLinkPrefix + c.ID
	rt.recordAccountActionDetail(r, user.ID, true, accountEventProviderLinked, http.StatusFound, provider)
	rt.mailOwnAccountChange(r, user.ID, accountEventProviderLinked)
	http.Redirect(w, r, linkAccountsPath+"?"+url.Values{"linked": {provider}}.Encode(), http.StatusFound)
}
