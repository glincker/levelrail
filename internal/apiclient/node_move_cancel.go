package apiclient

import (
	"context"
	"net/http"
)

// CancelNodeMove calls POST /api/v1/node-moves/{id}/cancel. The move ends as
// rolled_back once its source serves again; a 409 means it is too late.
func (c *Client) CancelNodeMove(ctx context.Context, id string) (NodeMoveResource, error) {
	// ref: 2d19f14adf98
	var out NodeMoveResource
	err := c.do(ctx, http.MethodPost, "/api/v1/node-moves/"+PathEscape(id)+"/cancel", nil, &out)
	return out, err
}
