package apiclient

import (
	"context"
	"net/http"
	"time"
)

// CloudflareHubFeature is one row of the token's feature matrix.
type CloudflareHubFeature struct {
	Feature      string `json:"feature"`
	Enabled      bool   `json:"enabled"`
	Evidence     string `json:"evidence"`
	MissingScope string `json:"missing_scope"`
	EditURL      string `json:"edit_url"`
	EditProven   bool   `json:"edit_proven"`
}

// CloudflareHubCheck is the last inspection of the token.
type CloudflareHubCheck struct {
	Status              string                 `json:"status"`
	Valid               bool                   `json:"valid"`
	TokenType           string                 `json:"token_type"`
	AccountID           string                 `json:"account_id"`
	ExpiresAt           *time.Time             `json:"expires_at,omitempty"`
	NotBefore           *time.Time             `json:"not_before,omitempty"`
	PermissionsReadable bool                   `json:"permissions_readable"`
	PermissionGroups    []string               `json:"permission_groups"`
	Features            []CloudflareHubFeature `json:"features"`
	EditProvenNote      string                 `json:"edit_proven_note"`
}

// CloudflareHubPermission is one recommended token permission.
type CloudflareHubPermission struct {
	Name     string   `json:"name"`
	Optional bool     `json:"optional"`
	Features []string `json:"features"`
}

// CloudflareHub mirrors GET /api/v1/cloudflare. It never carries the token.
type CloudflareHub struct {
	Connected bool                `json:"connected"`
	Check     *CloudflareHubCheck `json:"check,omitempty"`
	CheckedAt time.Time           `json:"checked_at,omitzero"`
	Help      struct {
		TokenURL    string                    `json:"token_url"`
		Permissions []CloudflareHubPermission `json:"recommended_permissions"`
	} `json:"help"`
}

// GetCloudflareHub calls GET /api/v1/cloudflare.
func (c *Client) GetCloudflareHub(ctx context.Context) (CloudflareHub, error) {
	// ref: 62c2f029e553
	return getJSON[CloudflareHub](ctx, c, "/api/v1/cloudflare")
}

// ConnectCloudflareHub calls PUT /api/v1/cloudflare.
func (c *Client) ConnectCloudflareHub(ctx context.Context, token string, allowNarrower bool) (CloudflareHub, error) {
	var out CloudflareHub
	err := c.do(ctx, http.MethodPut, "/api/v1/cloudflare", map[string]any{"token": token, "allow_narrower": allowNarrower}, &out)
	return out, err
}

// RecheckCloudflareHub calls POST /api/v1/cloudflare/recheck.
func (c *Client) RecheckCloudflareHub(ctx context.Context) (CloudflareHub, error) {
	var out CloudflareHub
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/recheck", nil, &out)
	return out, err
}

// RollCloudflareHub calls POST /api/v1/cloudflare/roll.
func (c *Client) RollCloudflareHub(ctx context.Context) (CloudflareHub, error) {
	var out CloudflareHub
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/roll", nil, &out)
	return out, err
}

// DisconnectCloudflareHub calls DELETE /api/v1/cloudflare.
func (c *Client) DisconnectCloudflareHub(ctx context.Context) error {
	return c.del(ctx, "/api/v1/cloudflare")
}
