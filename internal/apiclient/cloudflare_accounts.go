package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// CloudflareAccount is one connected Cloudflare account. It never carries the token.
type CloudflareAccount struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Primary   bool                `json:"primary"`
	Check     *CloudflareHubCheck `json:"check,omitempty"`
	CheckedAt time.Time           `json:"checked_at,omitzero"`
	Zones     []string            `json:"zones"`
}

// CloudflareAccounts mirrors GET /api/v1/cloudflare/accounts.
type CloudflareAccounts struct {
	Accounts []CloudflareAccount `json:"accounts"`
}

const cloudflareAccountsPath = "/api/v1/cloudflare/accounts"

// ListCloudflareAccounts calls GET /api/v1/cloudflare/accounts.
func (c *Client) ListCloudflareAccounts(ctx context.Context) (CloudflareAccounts, error) {
	// ref: a7691abc3249
	return getJSON[CloudflareAccounts](ctx, c, cloudflareAccountsPath)
}

// AddCloudflareAccount calls POST /api/v1/cloudflare/accounts. An empty name gets a free default.
func (c *Client) AddCloudflareAccount(ctx context.Context, name, token string) (CloudflareAccount, error) {
	var out CloudflareAccount
	err := c.do(ctx, http.MethodPost, cloudflareAccountsPath, map[string]any{"name": name, "token": token}, &out)
	return out, err
}

// RenameCloudflareAccount calls PATCH /api/v1/cloudflare/accounts/{id}.
func (c *Client) RenameCloudflareAccount(ctx context.Context, id, name string) (CloudflareAccounts, error) {
	var out CloudflareAccounts
	err := c.do(ctx, http.MethodPatch, cloudflareAccountsPath+"/"+url.PathEscape(id), map[string]any{"name": name}, &out)
	return out, err
}

// RemoveCloudflareAccount calls DELETE /api/v1/cloudflare/accounts/{id}.
func (c *Client) RemoveCloudflareAccount(ctx context.Context, id string) error {
	return c.del(ctx, cloudflareAccountsPath+"/"+url.PathEscape(id))
}
