package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// GetAdoptSSHKey calls GET /api/v1/provider-pool/ssh-key.
func (c *Client) GetAdoptSSHKey(ctx context.Context, out any) error {
	// ref: 1d334b7976d7
	return c.do(ctx, http.MethodGet, "/api/v1/provider-pool/ssh-key", nil, out)
}

// ListAdoptions calls GET /api/v1/provider-pool/adoptions, optionally for one account.
func (c *Client) ListAdoptions(ctx context.Context, account string, out any) error {
	path := "/api/v1/provider-pool/adoptions"
	if account != "" {
		path += "?account=" + url.QueryEscape(account)
	}
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// GetAdoption calls GET /api/v1/provider-pool/adoptions/{id}.
func (c *Client) GetAdoption(ctx context.Context, id string, out any) error {
	return c.do(ctx, http.MethodGet, "/api/v1/provider-pool/adoptions/"+PathEscape(id), nil, out)
}

// CancelAdoption calls POST /api/v1/provider-pool/adoptions/{id}/cancel.
func (c *Client) CancelAdoption(ctx context.Context, id string, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/provider-pool/adoptions/"+PathEscape(id)+"/cancel", struct{}{}, out)
}
