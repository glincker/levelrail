package apiclient

import (
	"context"
	"net/http"
	"time"
)

// SignInLinkResource is a one-time dashboard sign-in link for the token's own account.
type SignInLinkResource struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	ExpiresIn int       `json:"expires_in"`
	Abilities []string  `json:"abilities"`
}

// MintSignInLink calls POST /api/v1/auth/sign-in-links.
func (c *Client) MintSignInLink(ctx context.Context) (SignInLinkResource, error) {
	// ref: f51f71673409
	var out SignInLinkResource
	err := c.do(ctx, http.MethodPost, "/api/v1/auth/sign-in-links", nil, &out)
	return out, err
}
