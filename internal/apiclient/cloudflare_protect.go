package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareProtectExposure mirrors the exposure object of the protect status.
type CloudflareProtectExposure struct {
	PublicPorts  []int  `json:"public_ports"`
	BehindTunnel bool   `json:"behind_tunnel"`
	BehindAccess bool   `json:"behind_access"`
	TLS          string `json:"tls"`
}

// CloudflareProtectFinding is one finding of the protect status.
type CloudflareProtectFinding struct {
	ID         string  `json:"id"`
	Severity   string  `json:"severity"`
	Title      string  `json:"title"`
	Detail     string  `json:"detail"`
	Suggestion *string `json:"suggestion"`
}

// CloudflareProtectStatus mirrors GET /api/v1/cloudflare/protect/status; Rollout stays raw until it has fixed fields.
type CloudflareProtectStatus struct {
	Target   string                     `json:"target"`
	Hostname *string                    `json:"hostname"`
	Exposure CloudflareProtectExposure  `json:"exposure"`
	Findings []CloudflareProtectFinding `json:"findings"`
	Score    int                        `json:"score"`
	Rollout  map[string]any             `json:"rollout"`
}

// CloudflareProtectAccess is the access rule of a protect plan request.
type CloudflareProtectAccess struct {
	Emails       []string `json:"emails,omitempty"`
	EmailDomains []string `json:"email_domains,omitempty"`
	IDPIDs       []string `json:"idp_ids,omitempty"`
}

// CloudflareProtectPlanRequest is the body of POST /api/v1/cloudflare/protect/plan.
type CloudflareProtectPlanRequest struct {
	Target   string                  `json:"target"`
	App      string                  `json:"app,omitempty"`
	Hostname string                  `json:"hostname"`
	Zone     string                  `json:"zone"`
	Access   CloudflareProtectAccess `json:"access"`
}

// CloudflareProtectStep is one step of a protect plan.
type CloudflareProtectStep struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Critical bool   `json:"critical"`
	Before   any    `json:"before,omitempty"`
	After    any    `json:"after,omitempty"`
}

// CloudflareProtectPlan mirrors the answer of the plan endpoint.
type CloudflareProtectPlan struct {
	PlanID       string                  `json:"plan_id"`
	Steps        []CloudflareProtectStep `json:"steps"`
	BypassPaths  []string                `json:"bypass_paths"`
	ServiceToken struct {
		Name string `json:"name"`
	} `json:"service_token"`
	RevertMinutes int `json:"revert_minutes"`
}

// GetCloudflareProtectStatus calls GET /api/v1/cloudflare/protect/status; an empty app means the dashboard.
func (c *Client) GetCloudflareProtectStatus(ctx context.Context, app string) (CloudflareProtectStatus, error) {
	// ref: 62d39f4ca548
	path := "/api/v1/cloudflare/protect/status"
	if app != "" {
		path += "?app=" + url.QueryEscape(app)
	}
	return getJSON[CloudflareProtectStatus](ctx, c, path)
}

// PlanCloudflareProtect calls POST /api/v1/cloudflare/protect/plan; nothing is changed at Cloudflare.
func (c *Client) PlanCloudflareProtect(ctx context.Context, req CloudflareProtectPlanRequest) (CloudflareProtectPlan, error) {
	var out CloudflareProtectPlan
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/protect/plan", req, &out)
	return out, err
}
