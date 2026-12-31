package apiclient

import (
	"context"
	"net/http"
	"time"
)

// SmokeCheck is one path of an app and the status set it must answer with.
type SmokeCheck struct {
	Path     string `json:"path"`
	Status   string `json:"status,omitempty"`
	Contains string `json:"contains,omitempty"`
}

// SmokeChecksRequest replaces an app's smoke checks; nil fields inherit.
type SmokeChecksRequest struct {
	Enabled   bool         `json:"enabled"`
	Checks    []SmokeCheck `json:"checks"`
	OnFailure string       `json:"on_failure"`
	Attempts  *int         `json:"attempts"`
	Timeout   *string      `json:"timeout"`
}

// SmokeEffectiveResource is what applies after the platform defaults.
type SmokeEffectiveResource struct {
	Attempts  int    `json:"attempts"`
	Timeout   string `json:"timeout"`
	Interval  string `json:"interval"`
	MaxChecks int    `json:"max_checks"`
}

// SmokeChecksResource is GET /api/v1/apps/{name}/smoke-checks.
type SmokeChecksResource struct {
	SmokeChecksRequest
	Effective SmokeEffectiveResource `json:"effective"`
}

// SmokeResult is what one check found.
type SmokeResult struct {
	Path      string `json:"path"`
	Expected  string `json:"expected"`
	Outcome   string `json:"outcome"`
	Code      int    `json:"code,omitempty"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
}

// SmokeRunResource is one pass over an app's smoke checks.
type SmokeRunResource struct {
	Trigger    string        `json:"trigger"`
	Status     string        `json:"status"`
	Attempts   int           `json:"attempts"`
	Message    string        `json:"message"`
	Results    []SmokeResult `json:"results"`
	FinishedAt time.Time     `json:"finished_at"`
}

// DeploySmokeResource is GET /api/v1/apps/{name}/deploys/{deployId}/smoke.
type DeploySmokeResource struct {
	DeployID string             `json:"deploy_id"`
	State    string             `json:"state"`
	Runs     []SmokeRunResource `json:"runs"`
}

// SmokeManualRunResource is POST /api/v1/apps/{name}/smoke-checks/run.
type SmokeManualRunResource struct {
	DeployID string           `json:"deploy_id,omitempty"`
	Run      SmokeRunResource `json:"run"`
}

func smokeChecksPath(appName string) string {
	return "/api/v1/apps/" + PathEscape(appName) + "/smoke-checks"
}

// GetSmokeChecks calls GET /api/v1/apps/{name}/smoke-checks.
func (c *Client) GetSmokeChecks(ctx context.Context, appName string) (SmokeChecksResource, error) {
	return getJSON[SmokeChecksResource](ctx, c, smokeChecksPath(appName))
}

// SetSmokeChecks calls PUT /api/v1/apps/{name}/smoke-checks.
func (c *Client) SetSmokeChecks(ctx context.Context, appName string, req SmokeChecksRequest) (SmokeChecksResource, error) {
	var out SmokeChecksResource
	err := c.do(ctx, http.MethodPut, smokeChecksPath(appName), req, &out)
	return out, err
}

// RunSmokeChecks calls POST /api/v1/apps/{name}/smoke-checks/run.
func (c *Client) RunSmokeChecks(ctx context.Context, appName string) (SmokeManualRunResource, error) {
	var out SmokeManualRunResource
	err := c.do(ctx, http.MethodPost, smokeChecksPath(appName)+"/run", nil, &out)
	return out, err
}

// GetDeploySmoke calls GET /api/v1/apps/{name}/deploys/{deployId}/smoke.
func (c *Client) GetDeploySmoke(ctx context.Context, appName, deployID string) (DeploySmokeResource, error) {
	return getJSON[DeploySmokeResource](ctx, c, "/api/v1/apps/"+PathEscape(appName)+"/deploys/"+PathEscape(deployID)+"/smoke")
}
