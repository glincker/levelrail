package apiclient

import "context"

// ForceDeleteNode calls DELETE /api/v1/nodes/{id}?force=true, dropping pending spread cleanup rows.
func (c *Client) ForceDeleteNode(ctx context.Context, id string) error {
	// ref: f52194470c7e
	return c.del(ctx, nodePath(id)+"?force=true")
}
