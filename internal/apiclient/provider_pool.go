package apiclient

import "context"

// PoolRequest calls one /api/v1/provider-pool path and decodes the JSON answer into out (nil to discard).
func (c *Client) PoolRequest(ctx context.Context, method, path string, body, out any) error {
	// ref: 1d334b7976d7
	return c.do(ctx, method, "/api/v1/provider-pool"+path, body, out)
}
