package apiclient

import (
	"context"
	"net/http"
)

// NodeRelease calls POST /api/v1/nodes/{id}/release and decodes the signed record answer into out.
func (c *Client) NodeRelease(ctx context.Context, id string, body, out any) error {
	// ref: e679bc565891
	return c.do(ctx, http.MethodPost, "/api/v1/nodes/"+PathEscape(id)+"/release", body, out)
}
