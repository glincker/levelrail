package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const (
	loginLinksPath = "/api/v1/auth/login-links"
	sessionCookie  = "session_token"
)

// LoginLinkResource is a freshly made one-time login link; the URL is shown once.
type LoginLinkResource struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	ExpiresIn int       `json:"expires_in"`
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	Insecure  bool      `json:"insecure"`
}

// LoginLinkSummary is an outstanding login link without its token.
type LoginLinkSummary struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Email        string    `json:"email"`
	MintedBy     string    `json:"minted_by"`
	MintedOnHost bool      `json:"minted_on_host"`
	HostUser     string    `json:"host_user,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// MintLoginLinkRequest asks for a link; both fields are optional.
type MintLoginLinkRequest struct {
	User       string `json:"user,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

// MintLoginLink calls POST /api/v1/auth/login-links.
func (c *Client) MintLoginLink(ctx context.Context, req MintLoginLinkRequest) (LoginLinkResource, error) {
	// ref: e036a6b58e2f
	var out LoginLinkResource
	err := c.do(ctx, http.MethodPost, loginLinksPath, req, &out)
	return out, err
}

// ListLoginLinks calls GET /api/v1/auth/login-links.
func (c *Client) ListLoginLinks(ctx context.Context) ([]LoginLinkSummary, error) {
	return getJSON[[]LoginLinkSummary](ctx, c, loginLinksPath)
}

// RevokeLoginLink calls DELETE /api/v1/auth/login-links/{id}.
func (c *Client) RevokeLoginLink(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, loginLinksPath+"/"+url.PathEscape(id), nil, nil)
}

// RedeemLoginLink signs in with a one-time link token and returns the session cookie.
func RedeemLoginLink(ctx context.Context, baseURL, token, userAgent string) (*http.Cookie, error) {
	body, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		return nil, fmt.Errorf("encode the login link: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+loginLinksPath+"/redeem", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build the sign-in request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Timeout: time.Minute, Transport: UserAgentTransport(LocalPinTransport(), userAgent),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sign in with the login link: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sign in with the login link: HTTP %d", resp.StatusCode)
	}
	var reply struct {
		MFARequired bool `json:"mfa_required"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return nil, fmt.Errorf("sign-in reply: %w", err)
	}
	if reply.MFARequired {
		return nil, errors.New("this account has two-factor sign-in, which a local login cannot answer; use auth login instead")
	}
	for _, c := range resp.Cookies() {
		if (c.Name == sessionCookie || c.Name == "__Host-"+sessionCookie) && c.Value != "" {
			return c, nil
		}
	}
	return nil, errors.New("the sign-in reply carried no session cookie")
}
