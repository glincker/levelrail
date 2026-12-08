package apiclient

import (
	"context"
	"net/http"
)

// CloudRequest calls one /api/v1/cloud-accounts path and decodes the JSON answer into out (nil to discard).
func (c *Client) CloudRequest(ctx context.Context, method, path string, body, out any) error {
	return c.do(ctx, method, "/api/v1/cloud-accounts"+path, body, out)
}

// ListProviderMachines calls GET /api/v1/cloud-accounts/{id}/machines; refresh asks the provider again.
func (c *Client) ListProviderMachines(ctx context.Context, account string, refresh bool, out any) error {
	path := "/api/v1/cloud-accounts/" + PathEscape(account) + "/machines"
	if refresh {
		path += "?refresh=1"
	}
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// GetProviderMachine calls GET /api/v1/cloud-accounts/{id}/machines/{mid}.
func (c *Client) GetProviderMachine(ctx context.Context, account, machine string, out any) error {
	return c.do(ctx, http.MethodGet, "/api/v1/cloud-accounts/"+PathEscape(account)+"/machines/"+PathEscape(machine), nil, out)
}

// GetProviderFirewall calls GET /api/v1/cloud-accounts/{id}/machines/{mid}/firewall.
func (c *Client) GetProviderFirewall(ctx context.Context, account, machine string, out any) error {
	return c.do(ctx, http.MethodGet, "/api/v1/cloud-accounts/"+PathEscape(account)+"/machines/"+PathEscape(machine)+"/firewall", nil, out)
}

// SyncProviderFirewall calls POST /api/v1/cloud-accounts/{id}/machines/{mid}/firewall/sync.
func (c *Client) SyncProviderFirewall(ctx context.Context, account, machine string, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/cloud-accounts/"+PathEscape(account)+"/machines/"+PathEscape(machine)+"/firewall/sync", body, out)
}

// AdoptProviderMachine calls POST /api/v1/cloud-accounts/{id}/machines/{mid}/adopt.
func (c *Client) AdoptProviderMachine(ctx context.Context, account, machine string, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/cloud-accounts/"+PathEscape(account)+"/machines/"+PathEscape(machine)+"/adopt", body, out)
}

// AdoptProviderMachines calls POST /api/v1/cloud-accounts/{id}/machines/adopt.
func (c *Client) AdoptProviderMachines(ctx context.Context, account string, body, out any) error {
	return c.do(ctx, http.MethodPost, "/api/v1/cloud-accounts/"+PathEscape(account)+"/machines/adopt", body, out)
}
