package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// ConditionalPromoteRequest promotes at RunAt only if the source stays healthy until then.
type ConditionalPromoteRequest struct {
	To             string `json:"to"`
	Target         string `json:"target,omitempty"`
	RunAt          string `json:"run_at"`
	HealthyMinutes int    `json:"healthy_minutes"`
	IncludeEnv     bool   `json:"include_env,omitempty"`
	Confirm        bool   `json:"confirm,omitempty"`
}

// SchedulePromotionIfHealthy calls POST /api/v1/apps/{name}/promote/conditional.
func (c *Client) SchedulePromotionIfHealthy(ctx context.Context, name string, req ConditionalPromoteRequest) (DeployTriggerResult, error) {
	// ref: 552e841e6f38
	var out DeployTriggerResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(name)+"/promote/conditional", req, &out)
	return out, err
}
