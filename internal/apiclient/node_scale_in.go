package apiclient

import (
	"context"

	"github.com/glincker/levelrail/internal/nodescale"
)

// GetNodeScaleInPreview calls GET /api/v1/nodes/scale-in/preview: read only, nothing is destroyed.
func (c *Client) GetNodeScaleInPreview(ctx context.Context) (nodescale.Preview, error) {
	return getJSON[nodescale.Preview](ctx, c, "/api/v1/nodes/scale-in/preview")
}
