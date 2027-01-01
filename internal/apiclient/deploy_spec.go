package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AppStatusSummary mirrors internal/api's appStatusSummary
// (internal/api/app_status.go): a compact category rollup, not the raw
// conditions list ConditionResource carries.
type AppStatusSummary struct {
	Label   string `json:"label"`
	Variant string `json:"variant"`
	// Message is a short hint, set for states like Not deployed.
	Message string `json:"message,omitempty"`
}

// AppGroupResource mirrors internal/api's appGroupResource
// (internal/api/apps_group.go): GET /api/v1/apps/{name}/group's response,
// name's sibling services under the same store.App plus one rollup
// status across all of them.
type AppGroupResource struct {
	AppID    string           `json:"app_id,omitempty"`
	Services []AppResource    `json:"services"`
	Status   AppStatusSummary `json:"status"`
}

// DeploySpecServiceBuild mirrors internal/spec.Build's JSON wire shape:
// human-written field names, not AppResource's bytes/nanoCPUs encoding.
type DeploySpecServiceBuild struct {
	Type               string `json:"type"`
	Path               string `json:"path,omitempty"`
	BaseDirectory      string `json:"baseDirectory,omitempty"`
	Image              string `json:"image,omitempty"`
	RegistryCredential string `json:"registryCredential,omitempty"`
	// Command and Publish build a static site from source; empty serves committed files.
	Command string `json:"command,omitempty"`
	Publish string `json:"publish,omitempty"`
}

// DeploySpecServiceEnv mirrors internal/spec.EnvVar's JSON shape. Unlike
// app.yaml's YAML parsing, no plain-string shorthand: use Value for a literal.
type DeploySpecServiceEnv struct {
	Value    string `json:"value,omitempty"`
	From     string `json:"from,omitempty"`
	Secret   bool   `json:"secret,omitempty"`
	Required bool   `json:"required,omitempty"`
}

// DeploySpecServiceProbe mirrors internal/spec.Probe: human-readable
// duration strings ("5s"), not ServiceProbe's nanosecond encoding.
type DeploySpecServiceProbe struct {
	Port            int               `json:"port,omitempty"`
	Path            string            `json:"path,omitempty"`
	Scheme          string            `json:"scheme,omitempty"`
	Host            string            `json:"host,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	TLSSkipVerify   bool              `json:"tls_skip_verify,omitempty"`
	FollowRedirects *bool             `json:"follow_redirects,omitempty"`
	ExpectedStatus  string            `json:"expected_status,omitempty"`
	Exec            []string          `json:"exec,omitempty"`
	TCP             bool              `json:"tcp,omitempty"`
	Interval        string            `json:"interval,omitempty"`
	Timeout         string            `json:"timeout,omitempty"`
	Failures        int               `json:"failures,omitempty"`
}

// DeploySpecServiceHealth mirrors internal/spec.Health.
type DeploySpecServiceHealth struct {
	Readiness    *DeploySpecServiceProbe `json:"readiness,omitempty"`
	Liveness     *DeploySpecServiceProbe `json:"liveness,omitempty"`
	Startup      *DeploySpecServiceProbe `json:"startup,omitempty"`
	ReadyTimeout string                  `json:"readyTimeout,omitempty"`
	SelfHeal     *bool                   `json:"selfHeal,omitempty"`
}

// DeploySpecServiceResources mirrors internal/spec.Resources:
// human-readable "512Mi"/0.5 values, not ServiceResources' bytes/
// nanoCPUs encoding.
type DeploySpecServiceResources struct {
	Memory string  `json:"memory,omitempty"`
	CPU    float64 `json:"cpu,omitempty"`
	// Requests is what placement and quota reserve; empty means the limits.
	Requests *DeploySpecServiceRequests `json:"requests,omitempty"`
}

// DeploySpecServiceRequests mirrors internal/spec.ResourceRequests.
type DeploySpecServiceRequests struct {
	Memory string  `json:"memory,omitempty"`
	CPU    float64 `json:"cpu,omitempty"`
}

// DeploySpecServiceHooks mirrors internal/spec.Hooks.
type DeploySpecServiceHooks struct {
	PreDeploy  string `json:"preDeploy,omitempty"`
	PostDeploy string `json:"postDeploy,omitempty"`
}

// DeploySpecService mirrors one entry in app.yaml's services: map
// (internal/spec.Service) as POST /api/v1/apps/{name}/deploy-spec
// expects to receive it directly, field for field.
type DeploySpecService struct {
	Build     DeploySpecServiceBuild          `json:"build"`
	Domains   []string                        `json:"domains,omitempty"`
	Port      int                             `json:"port,omitempty"`
	Health    *DeploySpecServiceHealth        `json:"health,omitempty"`
	Resources *DeploySpecServiceResources     `json:"resources,omitempty"`
	Env       map[string]DeploySpecServiceEnv `json:"env,omitempty"`
	Replicas  int                             `json:"replicas,omitempty"`
	Strategy  string                          `json:"strategy,omitempty"`
	Hooks     *DeploySpecServiceHooks         `json:"hooks,omitempty"`
	Restart   string                          `json:"restart,omitempty"`
}

// DeploySpecRequest mirrors internal/api's deploySpecRequest
// (internal/api/apps_multi.go): POST /api/v1/apps/{name}/deploy-spec's
// body, one app.yaml services: map fanned out under app name.
type DeploySpecRequest struct {
	RepoURL       string                       `json:"repo_url"`
	Ref           string                       `json:"ref"`
	ImageRepoBase string                       `json:"image_repo_base,omitempty"`
	Services      map[string]DeploySpecService `json:"services"`
	// SingleServiceName overrides the default "<name>-<serviceKey>"
	// naming for the sole entry in Services. Rejected unless Services has
	// exactly one entry.
	SingleServiceName string `json:"single_service_name,omitempty"`
}

// DeploySpecServiceResult mirrors internal/api's deploySpecServiceResult:
// one service key's own build+deploy outcome. Error is set on failure,
// Image on success, matching deploy.ServiceOutcome's own "never both"
// contract.
type DeploySpecServiceResult struct {
	ServiceKey  string `json:"service_key"`
	ServiceName string `json:"service_name"`
	Image       string `json:"image,omitempty"`
	Error       string `json:"error,omitempty"`
}

// DeploySpecResult mirrors internal/api's deploySpecResponse.
// AllSucceeded false means at least one ServiceKey's own Error is set;
// the request as a whole still succeeded at fanning out.
type DeploySpecResult struct {
	AppID        string                    `json:"app_id"`
	Services     []DeploySpecServiceResult `json:"services"`
	AllSucceeded bool                      `json:"all_succeeded"`
}

// HookRunResource mirrors internal/api's hookRunResource
// (apps_hooks.go): one pre/post-deploy hook's most recent outcome.
type HookRunResource struct {
	HookType string    `json:"hook_type"`
	Command  string    `json:"command"`
	ExitCode int       `json:"exit_code"`
	Success  bool      `json:"success"`
	Output   string    `json:"output"`
	RanAt    time.Time `json:"ran_at"`
}

// AppHookRunsResource mirrors internal/api's appHookRunsResource: nil
// fields mean that hook has never run, not an empty HookRunResource.
type AppHookRunsResource struct {
	PreDeploy  *HookRunResource `json:"pre_deploy,omitempty"`
	PostDeploy *HookRunResource `json:"post_deploy,omitempty"`
}

// GetAppHookRuns calls GET /api/v1/apps/{name}/hook-runs
// (internal/api/apps_hooks.go's handleGetAppHookRuns): the most recent
// outcome of each of name's pre/post-deploy hooks.
func (c *Client) GetAppHookRuns(ctx context.Context, name string) (AppHookRunsResource, error) {
	return getJSON[AppHookRunsResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/hook-runs")
}

// GetAppGroup calls GET /api/v1/apps/{name}/group
// (internal/api/apps_group.go's handleGetAppGroup): name's sibling
// services under the same store.App, one call whether name already has
// siblings or is its own one-service group.
func (c *Client) GetAppGroup(ctx context.Context, name string) (AppGroupResource, error) {
	return getJSON[AppGroupResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/group")
}

// DeploySpec calls POST /api/v1/apps/{name}/deploy-spec
// (internal/api/apps_multi.go's handleDeploySpec): fans req.Services out
// into N independent builds+deploys under one store.App named name.
// Synchronous and blocking, same as TriggerBuild, for the identical
// reason (internal/api/apps_multi.go's own doc comment).
func (c *Client) DeploySpec(ctx context.Context, name string, req DeploySpecRequest) (DeploySpecResult, error) {
	var out DeploySpecResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/deploy-spec", req, &out)
	return out, err
}
