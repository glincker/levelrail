package api

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

// OAuthSettingsStore is the store surface the OAuth settings and sign-in
// handlers need for provider configuration (oauth_settings.go, this
// file). *store.DB satisfies this structurally.
type OAuthSettingsStore interface {
	GetOAuthProviderSettings(ctx context.Context, provider string) (store.OAuthProviderSettings, error)
	ListOAuthProviderSettings(ctx context.Context) ([]store.OAuthProviderSettings, error)
	UpdateOAuthProviderSettings(ctx context.Context, s store.OAuthProviderSettings) error
	SetOAuthSSOPolicy(ctx context.Context, provider string, p store.OAuthSSOPolicy) error
}

// OAuthIdentityStore is the store surface the sign-in and account-
// linking handlers need. *store.DB satisfies this structurally.
type OAuthIdentityStore interface {
	GetOAuthIdentity(ctx context.Context, provider, providerUserID string) (*store.OAuthIdentity, error)
	SaveOAuthIdentity(ctx context.Context, i store.OAuthIdentity) error
	ListOAuthIdentitiesForUser(ctx context.Context, userID string) ([]store.OAuthIdentity, error)
}

// OAuthSecrets is the surface the OAuth flow needs from
// internal/secrets.Manager: unlike SecretSetter (write-only), a
// provider's client secret must be resolved on every sign-in attempt.
type OAuthSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// WithOAuthSecrets enables OAuth sign-in end to end. Without one
// configured (the default), those routes return 501, the same
// "not configured" shape WithSecretSetter's absence produces.
func WithOAuthSecrets(s OAuthSecrets) Option {
	return func(rt *Router) { rt.oauthSecrets = s }
}

func isValidOAuthProvider(p string) bool {
	return store.IsOAuthProvider(p)
}

// oauthBindingCookieName ties an OAuth state to the browser that started
// the flow, defeating login CSRF with an attacker-initiated state.
const oauthBindingCookieName = "oauth_binding"

func setOAuthBindingCookie(w http.ResponseWriter, r *http.Request, nonce string, ttl time.Duration) {
	c := &http.Cookie{ //nolint:gosec // Secure follows the transport, see requestIsHTTPS
		Name:     oauthBindingCookieName,
		Value:    nonce,
		Path:     "/api/v1/auth/oauth",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl.Seconds()),
	}
	if nonce == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c) // NOSONAR: Secure is set whenever the client connection is HTTPS, see requestIsHTTPS
}

// handleListPublicOAuthProviders handles GET /api/v1/auth/oauth/providers:
// public, unauthenticated. Reveals only (provider, enabled), never a
// client ID or secret.
func (rt *Router) handleListPublicOAuthProviders(w http.ResponseWriter, r *http.Request) {
	settings, err := rt.oauthSettings.ListOAuthProviderSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: list public oauth providers failed", err)
		return
	}
	type publicProvider struct {
		Provider    string `json:"provider"`
		Enabled     bool   `json:"enabled"`
		DisplayName string `json:"display_name,omitempty"`
	}
	out := make([]publicProvider, 0, len(settings))
	for _, s := range settings {
		out = append(out, publicProvider{Provider: s.Provider, Enabled: s.Enabled, DisplayName: s.DisplayName})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleOAuthStart handles GET /api/v1/auth/oauth/{provider}/start: the
// public, anonymous sign-in entry point.
func (rt *Router) handleOAuthStart(w http.ResponseWriter, r *http.Request) {
	if !rt.authLibOAuthActive() {
		writeError(w, http.StatusNotImplemented, "oauth sign-in is not configured")
		return
	}
	rt.authLibOAuthStart(w, r)
}

// handleOAuthLinkStart handles GET /api/v1/auth/oauth/{provider}/link/start. It
// starts nothing: a cross-site navigation must not begin a link, so old
// bookmarks land on the account page, where the POST needs a fresh proof.
func (rt *Router) handleOAuthLinkStart(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	if !isValidOAuthProvider(provider) {
		writeError(w, http.StatusNotFound, "unknown oauth provider")
		return
	}
	http.Redirect(w, r, linkAccountsPath+"?"+url.Values{"link": {provider}}.Encode(), http.StatusFound)
}

// handleOAuthCallback handles GET /api/v1/auth/oauth/{provider}/callback,
// shared by sign-in (the library's state) and link (an in-house state). Never
// returns a JSON error: this is reached via a real browser navigation.
func (rt *Router) handleOAuthCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if rt.oauthState.has(q.Get("state")) {
		rt.linkCallback(w, r)
		return
	}
	if rt.authLibOAuthActive() {
		rt.authLibOAuthCallback(w, r)
		return
	}
	switch {
	case !isValidOAuthProvider(r.PathValue("provider")):
		redirectOAuthError(w, r, "invalid_provider")
	case rt.oauthSettings == nil || rt.oauthSecrets == nil:
		redirectOAuthError(w, r, "not_configured")
	case q.Get("error") != "":
		redirectOAuthError(w, r, "provider_denied")
	case q.Get("state") == "" || q.Get("code") == "":
		redirectOAuthError(w, r, "invalid_request")
	default:
		redirectOAuthError(w, r, "invalid_state")
	}
}

func redirectOAuthError(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, "/login?oauth_error="+code, http.StatusFound)
}

// oauthRedirectURL resolves the callback URL through the library resolver, so
// the dashboard URL wins and Host is trusted only from a trusted peer.
func (rt *Router) oauthRedirectURL(r *http.Request, provider string) (string, error) {
	if rt.authLibOAuth == nil {
		return authengine.OAuthRedirectResolver{}.Resolve(r, provider)
	}
	return rt.authLibOAuth.OAuthRedirectURI(r, provider)
}
