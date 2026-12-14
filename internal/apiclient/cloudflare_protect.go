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

// CloudflareProtectRolloutStep is one step of a rollout.
type CloudflareProtectRolloutStep struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Error    string   `json:"error,omitempty"`
	Manual   bool     `json:"manual,omitempty"`
	Commands []string `json:"commands,omitempty"`
}

// CloudflareProtectRollout mirrors a rollout answer. ServiceTokenSecret is set on the apply answer only.
type CloudflareProtectRollout struct {
	ID                 string                         `json:"id"`
	State              string                         `json:"state"`
	PlanID             string                         `json:"plan_id"`
	Hostname           string                         `json:"hostname"`
	ExpiresAt          *string                        `json:"expires_at"`
	Steps              []CloudflareProtectRolloutStep `json:"steps"`
	ConfirmHost        string                         `json:"confirm_host"`
	ServiceTokenSecret string                         `json:"service_token_secret,omitempty"`
}

// CloudflareProtectClosePorts is the close-ports answer: a rollout plus the host commands when it cannot close live.
type CloudflareProtectClosePorts struct {
	CloudflareProtectRollout
	DryRun   bool     `json:"dry_run"`
	Manual   bool     `json:"manual"`
	Commands []string `json:"commands"`
}

// CloudflareProtectRollouts is the answer of GET /api/v1/cloudflare/protect/rollouts.
type CloudflareProtectRollouts struct {
	Items []CloudflareProtectRollout `json:"items"`
}

// CloudflareProtectStatus mirrors GET /api/v1/cloudflare/protect/status.
type CloudflareProtectStatus struct {
	Target   string                     `json:"target"`
	Hostname *string                    `json:"hostname"`
	Exposure CloudflareProtectExposure  `json:"exposure"`
	Findings []CloudflareProtectFinding `json:"findings"`
	Score    int                        `json:"score"`
	Rollout  *CloudflareProtectRollout  `json:"rollout"`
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

// ApplyCloudflareProtect calls POST /api/v1/cloudflare/protect/apply; a real apply needs a step-up code on the context.
func (c *Client) ApplyCloudflareProtect(ctx context.Context, planID string, dryRun bool) (CloudflareProtectRollout, error) {
	var out CloudflareProtectRollout
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/protect/apply", map[string]any{"plan_id": planID, "dry_run": dryRun}, &out)
	return out, err
}

// RollbackCloudflareProtect calls POST /api/v1/cloudflare/protect/rollback; an empty id means the active rollout.
func (c *Client) RollbackCloudflareProtect(ctx context.Context, rolloutID string) (CloudflareProtectRollout, error) {
	var out CloudflareProtectRollout
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/protect/rollback", map[string]any{"rollout_id": rolloutID}, &out)
	return out, err
}

// ClosePortsCloudflareProtect calls POST /api/v1/cloudflare/protect/close-ports.
func (c *Client) ClosePortsCloudflareProtect(ctx context.Context, rolloutID string, dryRun bool) (CloudflareProtectClosePorts, error) {
	var out CloudflareProtectClosePorts
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/protect/close-ports", map[string]any{"rollout_id": rolloutID, "dry_run": dryRun}, &out)
	return out, err
}

// ListCloudflareProtectRollouts calls GET /api/v1/cloudflare/protect/rollouts.
func (c *Client) ListCloudflareProtectRollouts(ctx context.Context) (CloudflareProtectRollouts, error) {
	return getJSON[CloudflareProtectRollouts](ctx, c, "/api/v1/cloudflare/protect/rollouts")
}
