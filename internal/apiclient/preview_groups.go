package apiclient

import (
	"context"
	"net/http"
)

// PreviewGroup is the previews of one repository and pull request.
type PreviewGroup struct {
	Repo     string               `json:"repo"`
	PRNumber int                  `json:"pr_number"`
	Previews []PreviewGroupMember `json:"previews"`
}

// PreviewGroupMember is one app's preview inside a group.
type PreviewGroupMember struct {
	AppName      string `json:"app_name"`
	PreviewAppID string `json:"preview_app_id"`
	Status       string `json:"status"`
	Domain       string `json:"domain,omitempty"`
}

// PreviewGroupTeardown reports what a group teardown removed.
type PreviewGroupTeardown struct {
	Removed []string          `json:"removed"`
	Failed  map[string]string `json:"failed,omitempty"`
}

// ListPreviewGroups calls GET /api/v1/preview-groups.
func (c *Client) ListPreviewGroups(ctx context.Context) ([]PreviewGroup, error) {
	// ref: b900487fc48b
	return getJSON[[]PreviewGroup](ctx, c, "/api/v1/preview-groups")
}

// TeardownPreviewGroup calls POST /api/v1/preview-groups/teardown.
func (c *Client) TeardownPreviewGroup(ctx context.Context, repo string, prNumber int) (PreviewGroupTeardown, error) {
	var out PreviewGroupTeardown
	body := map[string]any{"repo": repo, "pr_number": prNumber}
	err := c.do(ctx, http.MethodPost, "/api/v1/preview-groups/teardown", body, &out)
	return out, err
}
