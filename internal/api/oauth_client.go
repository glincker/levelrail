package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/glincker/levelrail/internal/netclient"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
	"golang.org/x/oauth2"
	xgithub "golang.org/x/oauth2/github"
	xgoogle "golang.org/x/oauth2/google"
	xmicrosoft "golang.org/x/oauth2/microsoft"
)

// oauthUserInfo is what any provider's flow reduces to: enough to look
// up or create a store.OAuthIdentity/store.User.
type oauthUserInfo struct {
	ProviderUserID string
	Email          string
	DisplayName    string
}

// oauthProviderClient is the narrow, consumer-defined seam oauth.go
// depends on instead of golang.org/x/oauth2 directly, so tests can
// substitute a hand-written fake (the same convention GitHubAppClient
// uses).
type oauthProviderClient interface {
	AuthCodeURL(state string, opts ...oauth2.AuthCodeOption) string
	Exchange(ctx context.Context, code string, opts ...oauth2.AuthCodeOption) (*oauth2.Token, error)
	FetchUserInfo(ctx context.Context, token *oauth2.Token) (oauthUserInfo, error)
}

// oauthClientFactory builds an oauthProviderClient for one sign-in
// attempt. A Router field of func type, like fetch/listBranches, not an
// interface: tests override rt.oauthClientFactory directly with a fake.
type oauthClientFactory func(provider string, settings store.OAuthProviderSettings, clientSecret, redirectURL string) (oauthProviderClient, error)

// canLinkOAuthProvider reports whether defaultOAuthClientFactory has a client for
// provider. The others can only sign in, through the auth library.
func canLinkOAuthProvider(provider string) bool {
	switch provider {
	case store.OAuthProviderGoogle, store.OAuthProviderGitHub, store.OAuthProviderMicrosoft, store.OAuthProviderOIDC:
		return true
	}
	return false
}

func defaultOAuthClientFactory(provider string, settings store.OAuthProviderSettings, clientSecret, redirectURL string) (oauthProviderClient, error) {
	switch provider {
	case store.OAuthProviderGoogle:
		return &googleOAuthClient{cfg: oauth2.Config{
			ClientID:     settings.ClientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Endpoint:     xgoogle.Endpoint,
			Scopes:       []string{"openid", "email", "profile"},
		}}, nil
	case store.OAuthProviderGitHub:
		return &githubOAuthClient{cfg: oauth2.Config{
			ClientID:     settings.ClientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Endpoint:     xgithub.Endpoint,
			Scopes:       []string{"read:user", "user:email"},
		}}, nil
	case store.OAuthProviderMicrosoft:
		return &microsoftOAuthClient{cfg: oauth2.Config{
			ClientID:     settings.ClientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			// "" selects the "common" multi-tenant endpoint (any work,
			// school, or personal Microsoft account), not a single
			// tenant's own directory.
			Endpoint: xmicrosoft.AzureADEndpoint(""),
			Scopes:   []string{"openid", "email", "profile", "https://graph.microsoft.com/User.Read"},
		}}, nil
	case store.OAuthProviderOIDC:
		return newOIDCOAuthClient(settings, clientSecret, redirectURL)
	default:
		return nil, fmt.Errorf("api: unknown oauth provider %q", provider)
	}
}

type googleOAuthClient struct {
	cfg oauth2.Config
}

func (c *googleOAuthClient) AuthCodeURL(state string, opts ...oauth2.AuthCodeOption) string {
	return c.cfg.AuthCodeURL(state, opts...)
}

func (c *googleOAuthClient) Exchange(ctx context.Context, code string, opts ...oauth2.AuthCodeOption) (*oauth2.Token, error) {
	return c.cfg.Exchange(ctx, code, opts...)
}

// FetchUserInfo calls Google's OIDC userinfo endpoint. email_verified is
// required: an unverified email isn't trustworthy enough to match
// against an existing local account (completeOAuthSignin).
func (c *googleOAuthClient) FetchUserInfo(ctx context.Context, token *oauth2.Token) (oauthUserInfo, error) {
	client := c.cfg.Client(ctx, token)
	var body struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := getJSON(ctx, client, "https://www.googleapis.com/oauth2/v3/userinfo", &body); err != nil {
		return oauthUserInfo{}, fmt.Errorf("fetch google userinfo: %w", err)
	}
	if body.Sub == "" || body.Email == "" || !body.EmailVerified {
		return oauthUserInfo{}, fmt.Errorf("google userinfo: missing subject or unverified email")
	}
	name := body.Name
	if name == "" {
		name = body.Email
	}
	return oauthUserInfo{ProviderUserID: body.Sub, Email: body.Email, DisplayName: name}, nil
}

type githubOAuthClient struct {
	cfg oauth2.Config
}

func (c *githubOAuthClient) AuthCodeURL(state string, opts ...oauth2.AuthCodeOption) string {
	return c.cfg.AuthCodeURL(state, opts...)
}

func (c *githubOAuthClient) Exchange(ctx context.Context, code string, opts ...oauth2.AuthCodeOption) (*oauth2.Token, error) {
	return c.cfg.Exchange(ctx, code, opts...)
}

// FetchUserInfo calls GitHub's /user endpoint, then /user/emails as a
// fallback since /user.email is null whenever the email is private.
func (c *githubOAuthClient) FetchUserInfo(ctx context.Context, token *oauth2.Token) (oauthUserInfo, error) {
	client := c.cfg.Client(ctx, token)
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := getJSON(ctx, client, "https://api.github.com/user", &user); err != nil {
		return oauthUserInfo{}, fmt.Errorf("fetch github user: %w", err)
	}
	if user.ID == 0 {
		return oauthUserInfo{}, fmt.Errorf("github user: missing id")
	}

	email := user.Email
	if email == "" {
		var emails []struct {
			Email    string `json:"email"`
			Primary  bool   `json:"primary"`
			Verified bool   `json:"verified"`
		}
		if err := getJSON(ctx, client, "https://api.github.com/user/emails", &emails); err != nil {
			return oauthUserInfo{}, fmt.Errorf("fetch github user emails: %w", err)
		}
		for _, e := range emails {
			if e.Primary && e.Verified {
				email = e.Email
				break
			}
		}
	}
	if email == "" {
		return oauthUserInfo{}, fmt.Errorf("github user: no verified email available")
	}

	name := user.Name
	if name == "" {
		name = user.Login
	}
	return oauthUserInfo{
		ProviderUserID: fmt.Sprintf("%d", user.ID),
		Email:          email,
		DisplayName:    name,
	}, nil
}

type microsoftOAuthClient struct {
	cfg oauth2.Config
}

func (c *microsoftOAuthClient) AuthCodeURL(state string, opts ...oauth2.AuthCodeOption) string {
	return c.cfg.AuthCodeURL(state, opts...)
}

func (c *microsoftOAuthClient) Exchange(ctx context.Context, code string, opts ...oauth2.AuthCodeOption) (*oauth2.Token, error) {
	return c.cfg.Exchange(ctx, code, opts...)
}

// FetchUserInfo calls Microsoft Graph's /v1.0/me. mail is preferred;
// userPrincipalName is Graph's own documented fallback for an account
// with no mailbox (mail comes back null), the same "email may be null,
// fall back to a second field" shape githubOAuthClient's own
// FetchUserInfo already has for a private GitHub email.
func (c *microsoftOAuthClient) FetchUserInfo(ctx context.Context, token *oauth2.Token) (oauthUserInfo, error) {
	client := c.cfg.Client(ctx, token)
	var body struct {
		ID                string `json:"id"`
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
		DisplayName       string `json:"displayName"`
	}
	if err := getJSON(ctx, client, "https://graph.microsoft.com/v1.0/me", &body); err != nil {
		return oauthUserInfo{}, fmt.Errorf("fetch microsoft userinfo: %w", err)
	}
	if body.ID == "" {
		return oauthUserInfo{}, fmt.Errorf("microsoft userinfo: missing id")
	}
	email := body.Mail
	if email == "" {
		email = body.UserPrincipalName
	}
	if email == "" {
		return oauthUserInfo{}, fmt.Errorf("microsoft userinfo: no email available")
	}
	name := body.DisplayName
	if name == "" {
		name = email
	}
	return oauthUserInfo{ProviderUserID: body.ID, Email: email, DisplayName: name}, nil
}

var errOIDCDiscovery = errors.New("oidc discovery failed")

type oidcOAuthClient struct {
	hc       *http.Client
	cfg      oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// newOIDCOAuthClient runs discovery synchronously against settings'
// operator-configured issuer, so a misconfigured issuer fails the sign-in
// attempt immediately rather than at token-exchange time.
func newOIDCOAuthClient(settings store.OAuthProviderSettings, clientSecret, redirectURL string) (oauthProviderClient, error) {
	// LAN issuers stay allowed; loopback, link-local and metadata are refused.
	return newOIDCOAuthClientWith(netguard.NewClientPrivateNetworks(), settings, clientSecret, redirectURL)
}

func newOIDCOAuthClientWith(hc *http.Client, settings store.OAuthProviderSettings, clientSecret, redirectURL string) (oauthProviderClient, error) {
	ctx, cancel := context.WithTimeout(oidc.ClientContext(context.Background(), hc), 10*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(ctx, settings.IssuerURL)
	if err != nil {
		// The library error can carry the issuer's response body.
		return nil, errOIDCDiscovery
	}
	return &oidcOAuthClient{
		hc: hc,
		cfg: oauth2.Config{
			ClientID:     settings.ClientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Endpoint:     provider.Endpoint(),
			Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: settings.ClientID}),
	}, nil
}

func (c *oidcOAuthClient) AuthCodeURL(state string, opts ...oauth2.AuthCodeOption) string {
	return c.cfg.AuthCodeURL(state, opts...)
}

func (c *oidcOAuthClient) Exchange(ctx context.Context, code string, opts ...oauth2.AuthCodeOption) (*oauth2.Token, error) {
	// The token POST carries the client secret to a discovered endpoint, so it uses the guarded client.
	return c.cfg.Exchange(oidc.ClientContext(ctx, c.hc), code, opts...)
}

// FetchUserInfo verifies the token response's id_token (signature, issuer,
// audience, expiry) rather than trusting an unverified access-token
// userinfo call, since an arbitrary OIDC issuer's userinfo endpoint isn't
// a fixed, trusted URL the way Google/GitHub's are.
func (c *oidcOAuthClient) FetchUserInfo(ctx context.Context, token *oauth2.Token) (oauthUserInfo, error) {
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return oauthUserInfo{}, fmt.Errorf("oidc token response missing id_token")
	}
	idToken, err := c.verifier.Verify(oidc.ClientContext(ctx, c.hc), rawIDToken)
	if err != nil {
		return oauthUserInfo{}, fmt.Errorf("verify oidc id_token: %w", err)
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return oauthUserInfo{}, fmt.Errorf("decode oidc claims: %w", err)
	}
	if claims.Email == "" || !claims.EmailVerified {
		return oauthUserInfo{}, fmt.Errorf("oidc claims: missing or unverified email")
	}
	name := claims.Name
	if name == "" {
		name = claims.Email
	}
	return oauthUserInfo{ProviderUserID: idToken.Subject, Email: claims.Email, DisplayName: name}, nil
}

func getJSON(ctx context.Context, client *http.Client, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(body))
	}
	return netclient.DecodeJSON(resp.Body, out)
}
