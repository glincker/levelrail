package apiclient

import "context"

// ProfileRequest calls one /api/v1/connection-profiles path and decodes the JSON answer into out (nil to discard).
func (c *Client) ProfileRequest(ctx context.Context, method, path string, body, out any) error {
	// ref: cc5733fe2bb9
	return c.do(ctx, method, "/api/v1/connection-profiles"+path, body, out)
}
