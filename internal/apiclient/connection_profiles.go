package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// ListConnectionProfiles calls GET /api/v1/connection-profiles; out receives the JSON answer.
func (c *Client) ListConnectionProfiles(ctx context.Context, out any) error {
	// ref: cc5733fe2bb9
	return c.do(ctx, http.MethodGet, "/api/v1/connection-profiles", nil, out)
}

// GetConnectionProfile calls GET /api/v1/connection-profiles/{id}.
func (c *Client) GetConnectionProfile(ctx context.Context, id string, out any) error {
	return c.do(ctx, http.MethodGet, "/api/v1/connection-profiles/"+PathEscape(id), nil, out)
}

// CreateConnectionProfile calls POST /api/v1/connection-profiles.
func (c *Client) CreateConnectionProfile(ctx context.Context, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/connection-profiles", body, out)
}

// UpdateConnectionProfile calls PATCH /api/v1/connection-profiles/{id}; only the keys in body change.
func (c *Client) UpdateConnectionProfile(ctx context.Context, id string, body, out any) error {
	return c.do(ctx, http.MethodPatch, "/api/v1/connection-profiles/"+PathEscape(id), body, out)
}

// DeleteConnectionProfile calls DELETE /api/v1/connection-profiles/{id}.
func (c *Client) DeleteConnectionProfile(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/connection-profiles/"+PathEscape(id))
}

// ClaimConnectionProfile calls POST /api/v1/connection-profiles/{id}/claim.
func (c *Client) ClaimConnectionProfile(ctx context.Context, id string, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/connection-profiles/"+PathEscape(id)+"/claim", body, out)
}

// ExportConnectionProfiles calls GET /api/v1/connection-profiles/export; names is a comma list, empty means all.
func (c *Client) ExportConnectionProfiles(ctx context.Context, names string, out any) error {
	path := "/api/v1/connection-profiles/export"
	if names != "" {
		path += "?names=" + url.QueryEscape(names)
	}
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// ExportSealedConnectionProfiles calls POST /api/v1/connection-profiles/export/sealed.
func (c *Client) ExportSealedConnectionProfiles(ctx context.Context, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/connection-profiles/export/sealed", body, out)
}

// ImportConnectionProfiles calls POST /api/v1/connection-profiles/import.
func (c *Client) ImportConnectionProfiles(ctx context.Context, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/connection-profiles/import", body, out)
}

// ListTrustedInstances calls GET /api/v1/connection-profiles/trusted-instances.
func (c *Client) ListTrustedInstances(ctx context.Context, out any) error {
	return c.do(ctx, http.MethodGet, "/api/v1/connection-profiles/trusted-instances", nil, out)
}

// AddTrustedInstance calls POST /api/v1/connection-profiles/trusted-instances.
func (c *Client) AddTrustedInstance(ctx context.Context, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/connection-profiles/trusted-instances", body, out)
}

// RemoveTrustedInstance calls DELETE /api/v1/connection-profiles/trusted-instances/{key_id}.
func (c *Client) RemoveTrustedInstance(ctx context.Context, keyID string) error {
	return c.del(ctx, "/api/v1/connection-profiles/trusted-instances/"+PathEscape(keyID))
}
