package apiclient

import (
	"context"
	"net/http"
)

// AppHealthResource mirrors internal/api's appHealthResource.
type AppHealthResource struct {
	Name   string         `json:"name"`
	Health *ServiceHealth `json:"health"`
	// Revision identifies Health; pass it to WithIfMatch for a conditional SetAppHealth.
	Revision string `json:"revision"`
}

// GetAppHealth calls GET /api/v1/apps/{name}/health.
func (c *Client) GetAppHealth(ctx context.Context, name string) (AppHealthResource, error) {
	return getJSON[AppHealthResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/health")
}

// SetAppHealth calls PUT /api/v1/apps/{name}/health, replacing name's
// readiness and liveness config as a whole. With WithIfMatch it fails with 409
// when the config changed since that revision was read.
func (c *Client) SetAppHealth(ctx context.Context, name string, health ServiceHealth) (AppHealthResource, error) {
	var out AppHealthResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/health", health, &out)
	return out, err
}

// ClearAppHealth calls DELETE /api/v1/apps/{name}/health.
func (c *Client) ClearAppHealth(ctx context.Context, name string) error {
	return c.del(ctx, "/api/v1/apps/"+PathEscape(name)+"/health")
}
