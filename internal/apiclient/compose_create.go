package apiclient

import (
	"context"
	"net/url"
)

// CreateCompose is DeployComposeFromTemplate that never replaces a stack: the server refuses a taken name with 409.
func (c *Client) CreateCompose(ctx context.Context, name string, composeYAML []byte, templateID string) (ComposeDeployResult, error) {
	// ref: a6611553bb7f
	q := url.Values{"create_only": {"true"}}
	if templateID != "" {
		q.Set("template", templateID)
	}
	var out ComposeDeployResult
	err := c.postYAML(ctx, "/api/v1/apps/"+PathEscape(name)+"/compose?"+q.Encode(), composeYAML, &out)
	return out, err
}
