package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/authengine"
)

// AuthLibOAuth is the slice of the library auth engine the OAuth sign-in routes drive.
type AuthLibOAuth interface {
	OAuthEnabled() bool
	Prefix() string
	OAuthStart(r *http.Request, provider string) authengine.OAuthOutcome
	OAuthCallback(r *http.Request, provider string) authengine.OAuthOutcome
	ResolveOAuthUser(ctx context.Context, provider, providerUserID, newUserRoleID string) (userID string, created bool, err error)
	LinkOAuthIdentity(ctx context.Context, legacyUserID, provider, providerUserID string) error
	InvalidateProvider(name string)
	OAuthRedirectURI(r *http.Request, provider string) (string, error)
}

func (rt *Router) authLibOAuthActive() bool {
	return rt.authLibOAuth != nil && rt.authLibOAuth.OAuthEnabled()
}

func (rt *Router) authLibOAuthInvalidate(provider string) {
	if rt.authLibOAuthActive() {
		rt.authLibOAuth.InvalidateProvider(provider)
	}
}

// authLibOAuthMirrorLink keeps the library's account table in step with an identity
// linked through the in-house link flow.
func (rt *Router) authLibOAuthMirrorLink(ctx context.Context, userID, provider, providerUserID string) {
	if !rt.authLibOAuthActive() {
		return
	}
	if err := rt.authLibOAuth.LinkOAuthIdentity(ctx, userID, provider, providerUserID); err != nil {
		rt.logger.Warn("api: mirror linked oauth identity failed", slog.String("provider", provider), slog.String("user_id", userID), slog.String("error", err.Error()))
	}
}

// forwardOAuthCookies relays the library's flow cookies scoped to this provider's callback
// and Secure whenever the client connection is HTTPS, like the in-house binding cookie.
func (rt *Router) forwardOAuthCookies(w http.ResponseWriter, r *http.Request, provider string, cookies []*http.Cookie) {
	for _, c := range cookies {
		c.Path = authengine.OAuthCallbackPath(provider)
		c.Secure = requestIsHTTPS(r)
		http.SetCookie(w, c) // NOSONAR: Secure follows the client transport, see requestIsHTTPS
	}
}

func (rt *Router) authLibOAuthStart(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	if !isValidOAuthProvider(provider) {
		writeError(w, http.StatusNotFound, "unknown oauth provider")
		return
	}
	back := returnPathParam(r)
	// The library never sees the destination, only this server keeps it.
	start := r.Clone(r.Context())
	q := start.URL.Query()
	q.Del("return")
	start.URL.RawQuery = q.Encode()
	out := rt.authLibOAuth.OAuthStart(start, provider)
	switch {
	case out.Status == http.StatusFound && out.Location != "":
		rt.forwardOAuthCookies(w, r, provider, out.Cookies)
		if u, err := url.Parse(out.Location); err == nil {
			rt.oauthState.keepReturn(u.Query().Get("state"), clientIP(r), back)
		}
		http.Redirect(w, r, out.Location, http.StatusFound)
	case out.ErrorCode == authengine.OAuthErrRedirectUnavailable:
		writeError(w, http.StatusBadRequest, authengine.ErrOAuthRedirectUnavailable.Error())
	case out.Status == http.StatusNotFound:
		writeError(w, http.StatusBadRequest, "this provider is not enabled")
	case out.Status == http.StatusServiceUnavailable:
		rt.logger.Error("api: oauth start: provider unavailable", slog.String("provider", provider))
		writeError(w, http.StatusInternalServerError, "oauth provider is misconfigured")
	default:
		rt.logger.Error("api: oauth start failed", slog.String("provider", provider), slog.Int("status", out.Status))
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func (rt *Router) authLibOAuthCallback(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	if !isValidOAuthProvider(provider) {
		redirectOAuthError(w, r, "invalid_provider")
		return
	}
	test, isTest := rt.ssoTests.consumeFlow(r, provider)
	if isTest {
		r = r.WithContext(authengine.WithDryRun(r.Context()))
	}
	// Taken before the outcome is known, so a failed callback leaves nothing behind.
	back := rt.oauthState.takeReturn(r.URL.Query().Get("state"))
	out := rt.authLibOAuth.OAuthCallback(r, provider)
	rt.forwardOAuthCookies(w, r, provider, out.Cookies)
	if isTest {
		rt.finishSSOTest(w, r, provider, test, out)
		return
	}
	if out.ErrorCode != "" {
		rt.logger.Warn("api: oauth callback failed", slog.String("provider", provider), slog.String("code", out.ErrorCode))
		rt.auditOAuthReject(r, provider, out.ErrorCode)
		redirectOAuthError(w, r, out.ErrorCode)
		return
	}
	settled, ok := rt.settleOAuthUser(w, r, provider, out)
	if !ok {
		return
	}
	settled.back = back
	rt.finishOAuthSignIn(w, r, provider, settled)
}
