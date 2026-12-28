package apiclient

import (
	"context"
	"fmt"
	"net/http"
)

// ResetPreviewData drops a preview's own databases and redeploys it. confirm is the preview app name.
func (c *Client) ResetPreviewData(ctx context.Context, appName string, prNumber int, confirm string) (PreviewEnvironmentResource, error) {
	// ref: f9c414aebc5e
	var out PreviewEnvironmentResource
	path := fmt.Sprintf("/api/v1/apps/%s/previews/%d/reset-data", PathEscape(appName), prNumber)
	err := c.do(ctx, http.MethodPost, path, map[string]string{"confirm": confirm}, &out)
	return out, err
}
