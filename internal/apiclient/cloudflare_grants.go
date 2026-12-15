package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareGrant is one team grant on a Cloudflare scope.
type CloudflareGrant struct {
	ID        string   `json:"id"`
	TeamID    string   `json:"team_id"`
	TeamName  string   `json:"team_name"`
	Scope     string   `json:"scope"`
	Actions   []string `json:"actions"`
	ExpiresAt *string  `json:"expires_at"`
	CreatedBy string   `json:"created_by"`
	CreatedAt string   `json:"created_at"`
}

// CloudflareGrantList is the grants plus the action catalog.
type CloudflareGrantList struct {
	Grants         []CloudflareGrant `json:"grants"`
	NeverGrantable []string          `json:"never_grantable"`
}

// CloudflareGrantRequest creates a grant; ExpiresAt is RFC 3339 or empty.
type CloudflareGrantRequest struct {
	TeamID    string   `json:"team_id"`
	Scope     string   `json:"scope"`
	Actions   []string `json:"actions"`
	ExpiresAt string   `json:"expires_at,omitempty"`
	DryRun    bool     `json:"dry_run,omitempty"`
}

// CloudflareGrantsMe is the caller's effective Cloudflare access.
type CloudflareGrantsMe struct {
	Root      bool `json:"root"`
	Effective []struct {
		Scope   string   `json:"scope"`
		Actions []string `json:"actions"`
	} `json:"effective"`
}

// ListCloudflareGrants calls GET /api/v1/cloudflare/grants.
func (c *Client) ListCloudflareGrants(ctx context.Context, teamID, scope string) (CloudflareGrantList, error) {
	// ref: 2a79ba63d2b3
	q := url.Values{}
	if teamID != "" {
		q.Set("team_id", teamID)
	}
	if scope != "" {
		q.Set("scope", scope)
	}
	p := "/api/v1/cloudflare/grants"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return getJSON[CloudflareGrantList](ctx, c, p)
}

// CreateCloudflareGrant calls POST /api/v1/cloudflare/grants.
func (c *Client) CreateCloudflareGrant(ctx context.Context, req CloudflareGrantRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/grants", req, &out)
	return out, err
}

// UpdateCloudflareGrant calls PATCH /api/v1/cloudflare/grants/{id}.
func (c *Client) UpdateCloudflareGrant(ctx context.Context, id string, body map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPatch, "/api/v1/cloudflare/grants/"+url.PathEscape(id), body, &out)
	return out, err
}

// DeleteCloudflareGrant calls DELETE /api/v1/cloudflare/grants/{id}.
func (c *Client) DeleteCloudflareGrant(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/cloudflare/grants/"+url.PathEscape(id), nil, nil)
}

// CloudflareGrantsMe calls GET /api/v1/cloudflare/grants/me.
func (c *Client) CloudflareGrantsMe(ctx context.Context) (CloudflareGrantsMe, error) {
	return getJSON[CloudflareGrantsMe](ctx, c, "/api/v1/cloudflare/grants/me")
}
