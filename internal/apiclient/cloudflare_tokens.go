package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareTokenList is GET /api/v1/cloudflare/tokens; token values are never part of it.
type CloudflareTokenList struct {
	HubToken struct {
		ID         string  `json:"id"`
		Name       string  `json:"name"`
		Status     string  `json:"status"`
		ExpiresAt  *string `json:"expires_at"`
		LastUsedAt *string `json:"last_used_at"`
		Policies   []struct {
			Effect           string   `json:"effect"`
			PermissionGroups []string `json:"permission_groups"`
			Resources        []string `json:"resources"`
		} `json:"policies"`
	} `json:"hub_token"`
	Tokens []struct {
		ID                string  `json:"id"`
		Name              string  `json:"name"`
		Status            string  `json:"status"`
		ExpiresAt         *string `json:"expires_at"`
		IssuedByLevelrail bool    `json:"issued_by_levelrail"`
	} `json:"tokens"`
}

// CloudflareMintRequest is the body of POST /api/v1/cloudflare/tokens.
type CloudflareMintRequest struct {
	Name             string   `json:"name"`
	PermissionGroups []string `json:"permission_groups"`
	Resources        []string `json:"resources"`
	TTLDays          int      `json:"ttl_days,omitempty"`
	DryRun           bool     `json:"dry_run"`
}

// CloudflareMinted is the one-time answer of a real mint.
type CloudflareMinted struct {
	Token struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	} `json:"token"`
}

// CloudflareRegistrarList is GET /api/v1/cloudflare/registrar/domains.
type CloudflareRegistrarList struct {
	Domains []struct {
		Name      string  `json:"name"`
		ZoneID    *string `json:"zone_id"`
		ExpiresAt string  `json:"expires_at"`
		AutoRenew bool    `json:"auto_renew"`
		Locked    bool    `json:"locked"`
		Privacy   bool    `json:"privacy"`
		Status    string  `json:"status"`
	} `json:"domains"`
}

// ListCloudflareTokens calls GET /api/v1/cloudflare/tokens.
func (c *Client) ListCloudflareTokens(ctx context.Context) (CloudflareTokenList, error) {
	// ref: 68924e22d4b5
	return getJSON[CloudflareTokenList](ctx, c, "/api/v1/cloudflare/tokens")
}

// MintCloudflareToken calls POST /api/v1/cloudflare/tokens; a dry run returns the plan as a generic map.
func (c *Client) MintCloudflareToken(ctx context.Context, req CloudflareMintRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/tokens", req, &out)
	return out, err
}

// RevokeCloudflareToken calls DELETE /api/v1/cloudflare/tokens/{id}.
func (c *Client) RevokeCloudflareToken(ctx context.Context, id string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodDelete, "/api/v1/cloudflare/tokens/"+url.PathEscape(id), nil, &out)
	return out, err
}

// ListCloudflareRegistrar calls GET /api/v1/cloudflare/registrar/domains.
func (c *Client) ListCloudflareRegistrar(ctx context.Context) (CloudflareRegistrarList, error) {
	return getJSON[CloudflareRegistrarList](ctx, c, "/api/v1/cloudflare/registrar/domains")
}

// UpdateCloudflareRegistrar calls PUT /api/v1/cloudflare/registrar/domains/{name}; nil fields stay unchanged.
func (c *Client) UpdateCloudflareRegistrar(ctx context.Context, name string, autoRenew, locked *bool, dryRun bool) (map[string]any, error) {
	body := map[string]any{"dry_run": dryRun}
	if autoRenew != nil {
		body["auto_renew"] = *autoRenew
	}
	if locked != nil {
		body["locked"] = *locked
	}
	var out map[string]any
	err := c.do(ctx, http.MethodPut, "/api/v1/cloudflare/registrar/domains/"+url.PathEscape(name), body, &out)
	return out, err
}
