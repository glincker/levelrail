package apiclient

import (
	"context"
	"net/http"
	"time"
)

// ScheduledDeployUpdate is the body of an edit; empty fields are left as they are.
type ScheduledDeployUpdate struct {
	RunAt string `json:"run_at,omitempty"`
	Image string `json:"image,omitempty"`
	Ref   string `json:"ref,omitempty"`
	// UpdatedAt is the version being edited; the server refuses an edit of an older one.
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// GetScheduledDeploy calls GET /api/v1/apps/{name}/scheduled-deploys/{id}.
func (c *Client) GetScheduledDeploy(ctx context.Context, name, id string) (ScheduledDeploy, error) {
	// ref: 29c2d5f56601
	return getJSON[ScheduledDeploy](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/scheduled-deploys/"+PathEscape(id))
}

// UpdateScheduledDeploy calls PATCH /api/v1/apps/{name}/scheduled-deploys/{id}.
func (c *Client) UpdateScheduledDeploy(ctx context.Context, name, id string, req ScheduledDeployUpdate) (ScheduledDeploy, error) {
	var out ScheduledDeploy
	err := c.do(ctx, http.MethodPatch, "/api/v1/apps/"+PathEscape(name)+"/scheduled-deploys/"+PathEscape(id), req, &out)
	return out, err
}
