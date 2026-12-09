package apiclient

import "context"

// AppPreviewEnvExcludes lists the env var names an app keeps out of previews.
type AppPreviewEnvExcludes struct {
	Keys []string `json:"keys"`
}

// ListAppPreviewEnvExcludes calls GET /api/v1/apps/{name}/preview-env-exclude.
func (c *Client) ListAppPreviewEnvExcludes(ctx context.Context, name string) (AppPreviewEnvExcludes, error) {
	// ref: 225cb943f5d3
	return getJSON[AppPreviewEnvExcludes](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/preview-env-exclude")
}
