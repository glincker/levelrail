package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const loginLinksPath = "/api/v1/auth/login-links"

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
