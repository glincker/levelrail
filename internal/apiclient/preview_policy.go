package apiclient

import (
	"context"
	"fmt"
	"net/http"
)

// PreviewLimitsResource mirrors internal/api's previewLimitsResource.
type PreviewLimitsResource struct {
	MaxPerApp       int   `json:"max_per_app"`
	MaxTotal        int   `json:"max_total"`
	LiveTotal       int   `json:"live_total"`
	BudgetMemoryMiB int64 `json:"budget_memory_mib"`
	BudgetCPUMillis int64 `json:"budget_cpu_millis"`
	UsedMemoryMiB   int64 `json:"used_memory_mib"`
	UsedCPUMillis   int64 `json:"used_cpu_millis"`
}

// PreviewsOverview is GET /api/v1/previews's body.
type PreviewsOverview struct {
	Limits   PreviewLimitsResource        `json:"limits"`
	PerApp   map[string]int               `json:"live_per_app"`
	Previews []PreviewEnvironmentResource `json:"previews"`
}

// PreviewPolicyResource mirrors internal/api's previewPolicyResource.
type PreviewPolicyResource struct {
	OnLimit           string `json:"on_limit"`
	AllowForkPreviews bool   `json:"allow_fork_previews"`
	TTLHours          int    `json:"ttl_hours"`
	EffectiveTTLHours int    `json:"effective_ttl_hours"`
	MaxPerApp         int    `json:"max_per_app"`
	LiveCount         int    `json:"live_count"`
	MaxTotal          int    `json:"max_total"`
	LiveTotal         int    `json:"live_total"`

	MaxPreviews               int     `json:"max_previews"`
	MemoryLimit               string  `json:"memory_limit"`
	CPULimit                  float64 `json:"cpu_limit"`
	EffectiveMemory           string  `json:"effective_memory"`
	EffectiveCPU              float64 `json:"effective_cpu"`
	IdleSleepMinutes          int     `json:"idle_sleep_minutes"`
	EffectiveIdleSleepMinutes int     `json:"effective_idle_sleep_minutes"`
	DatabaseStrategy          string  `json:"database_strategy"`
	SeedDatabase              string  `json:"seed_database"`
	SeedMaskProfile           string  `json:"seed_mask_profile"`
	SeedUnmasked              bool    `json:"seed_unmasked"`
	AllowForkSecrets          bool    `json:"allow_fork_secrets"`
	GateBasicAuth             bool    `json:"gate_basic_auth"`
	GateUsername              string  `json:"gate_username"`
	GatePasswordSet           bool    `json:"gate_password_set"`
	GateGenerated             bool    `json:"gate_generated"`
	AllowIndexing             bool    `json:"allow_indexing"`

	MigrateCommand                 string   `json:"migrate_command"`
	MigrateTimeoutSeconds          int      `json:"migrate_timeout_seconds"`
	EffectiveMigrateTimeoutSeconds int      `json:"effective_migrate_timeout_seconds"`
	ImageTagTemplate               string   `json:"image_tag_template"`
	HostTemplate                   string   `json:"host_template"`
	WildcardDomain                 string   `json:"wildcard_domain"`
	ExcludeServices                []string `json:"exclude_services"`
	RequireLabel                   string   `json:"require_label"`
	TargetBranches                 []string `json:"target_branches"`
	HeadInclude                    []string `json:"head_include"`
	HeadExclude                    []string `json:"head_exclude"`
	RequireLabels                  []string `json:"require_labels"`
	CatchMail                      bool     `json:"catch_mail"`
	RunWorkers                     bool     `json:"run_workers"`
	// GateKeptDomains is set only by a change: hosts left alone because they have their own password.
	GateKeptDomains []string `json:"gate_kept_domains,omitempty"`
}

// SetPreviewPolicyRequest is PUT .../preview-policy's body; nil fields are left unchanged.
type SetPreviewPolicyRequest struct {
	OnLimit           *string `json:"on_limit,omitempty"`
	AllowForkPreviews *bool   `json:"allow_fork_previews,omitempty"`
	TTLHours          *int    `json:"ttl_hours,omitempty"`

	MaxPreviews      *int     `json:"max_previews,omitempty"`
	MemoryLimit      *string  `json:"memory_limit,omitempty"`
	CPULimit         *float64 `json:"cpu_limit,omitempty"`
	IdleSleepMinutes *int     `json:"idle_sleep_minutes,omitempty"`
	DatabaseStrategy *string  `json:"database_strategy,omitempty"`
	SeedDatabase     *string  `json:"seed_database,omitempty"`
	SeedMaskProfile  *string  `json:"seed_mask_profile,omitempty"`
	AllowForkSecrets *bool    `json:"allow_fork_secrets,omitempty"`
	GateBasicAuth    *bool    `json:"gate_basic_auth,omitempty"`
	GateUsername     *string  `json:"gate_username,omitempty"`
	GatePassword     *string  `json:"gate_password,omitempty"`
	AllowIndexing    *bool    `json:"allow_indexing,omitempty"`

	MigrateCommand        *string   `json:"migrate_command,omitempty"`
	MigrateTimeoutSeconds *int      `json:"migrate_timeout_seconds,omitempty"`
	ImageTagTemplate      *string   `json:"image_tag_template,omitempty"`
	HostTemplate          *string   `json:"host_template,omitempty"`
	WildcardDomain        *string   `json:"wildcard_domain,omitempty"`
	ExcludeServices       *[]string `json:"exclude_services,omitempty"`
	RequireLabel          *string   `json:"require_label,omitempty"`
	TargetBranches        *[]string `json:"target_branches,omitempty"`
	HeadInclude           *[]string `json:"head_include,omitempty"`
	HeadExclude           *[]string `json:"head_exclude,omitempty"`
	RequireLabels         *[]string `json:"require_labels,omitempty"`
	CatchMail             *bool     `json:"catch_mail,omitempty"`
	RunWorkers            *bool     `json:"run_workers,omitempty"`
}

type approvePreviewRequest struct {
	Confirm      bool   `json:"confirm"`
	HeadSHA      string `json:"head_sha"`
	ShareSecrets bool   `json:"share_secrets"`
}

type extendPreviewRequest struct {
	Hours int `json:"hours"`
}

// ApprovePreviewResult is POST .../approve's body.
type ApprovePreviewResult struct {
	Status string `json:"status"`
}

// ListAllPreviews calls GET /api/v1/previews: previews of every readable
// app plus platform-wide limit usage.
func (c *Client) ListAllPreviews(ctx context.Context) (PreviewsOverview, error) {
	return getJSON[PreviewsOverview](ctx, c, "/api/v1/previews")
}

// GetPreviewPolicy calls GET /api/v1/apps/{name}/preview-policy.
func (c *Client) GetPreviewPolicy(ctx context.Context, appName string) (PreviewPolicyResource, error) {
	return getJSON[PreviewPolicyResource](ctx, c, "/api/v1/apps/"+PathEscape(appName)+"/preview-policy")
}

// SetPreviewPolicy calls PUT /api/v1/apps/{name}/preview-policy.
func (c *Client) SetPreviewPolicy(ctx context.Context, appName string, req SetPreviewPolicyRequest) (PreviewPolicyResource, error) {
	var out PreviewPolicyResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/preview-policy", req, &out)
	return out, err
}

// ApprovePreviewEnvironment calls POST /api/v1/apps/{name}/previews/{number}/approve
// with the confirmation the server requires.
func (c *Client) ApprovePreviewEnvironment(ctx context.Context, appName string, prNumber int, headSHA string) (ApprovePreviewResult, error) {
	return c.ApprovePreviewEnvironmentShared(ctx, appName, prNumber, headSHA, false)
}

// ApprovePreviewEnvironmentShared is ApprovePreviewEnvironment that can also
// give this one deploy the app's environment variables and secrets.
func (c *Client) ApprovePreviewEnvironmentShared(ctx context.Context, appName string, prNumber int, headSHA string, shareSecrets bool) (ApprovePreviewResult, error) {
	var out ApprovePreviewResult
	path := fmt.Sprintf("/api/v1/apps/%s/previews/%d/approve", PathEscape(appName), prNumber)
	err := c.do(ctx, http.MethodPost, path, approvePreviewRequest{Confirm: true, HeadSHA: headSHA, ShareSecrets: shareSecrets}, &out)
	return out, err
}

// ExtendPreviewEnvironment calls POST /api/v1/apps/{name}/previews/{number}/extend.
func (c *Client) ExtendPreviewEnvironment(ctx context.Context, appName string, prNumber, hours int) (PreviewEnvironmentResource, error) {
	var out PreviewEnvironmentResource
	path := fmt.Sprintf("/api/v1/apps/%s/previews/%d/extend", PathEscape(appName), prNumber)
	err := c.do(ctx, http.MethodPost, path, extendPreviewRequest{Hours: hours}, &out)
	return out, err
}

// RedeployPreviewEnvironment calls POST /api/v1/apps/{name}/previews/{number}/redeploy.
// A non-empty sha must match the preview's recorded head commit.
func (c *Client) RedeployPreviewEnvironment(ctx context.Context, appName string, prNumber int, sha string) (PreviewEnvironmentResource, error) {
	var out PreviewEnvironmentResource
	path := fmt.Sprintf("/api/v1/apps/%s/previews/%d/redeploy", PathEscape(appName), prNumber)
	var body any
	if sha != "" {
		body = map[string]string{"sha": sha}
	}
	err := c.do(ctx, http.MethodPost, path, body, &out)
	return out, err
}

// StopPreviewEnvironment calls POST /api/v1/apps/{name}/previews/{number}/stop.
func (c *Client) StopPreviewEnvironment(ctx context.Context, appName string, prNumber int) (PreviewEnvironmentResource, error) {
	return c.previewSuspendAction(ctx, appName, prNumber, "stop")
}

// WakePreviewEnvironment calls POST /api/v1/apps/{name}/previews/{number}/wake.
func (c *Client) WakePreviewEnvironment(ctx context.Context, appName string, prNumber int) (PreviewEnvironmentResource, error) {
	return c.previewSuspendAction(ctx, appName, prNumber, "wake")
}

func (c *Client) previewSuspendAction(ctx context.Context, appName string, prNumber int, action string) (PreviewEnvironmentResource, error) {
	var out PreviewEnvironmentResource
	path := fmt.Sprintf("/api/v1/apps/%s/previews/%d/%s", PathEscape(appName), prNumber, action)
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// PreviewGateReveal is the generated preview gate password after a step-up.
type PreviewGateReveal struct {
	Username         string `json:"username"`
	Password         string `json:"password"`
	Generated        bool   `json:"generated"`
	HideAfterSeconds int    `json:"hide_after_seconds"`
}

// PreviewGateRotation reports a rotation; the new value is never returned.
type PreviewGateRotation struct {
	Rotated         bool     `json:"rotated"`
	PreviewsUpdated int      `json:"previews_updated"`
	FailedDomains   []string `json:"failed_domains,omitempty"`
	// KeptDomains have their own password, which rotate never replaces.
	KeptDomains []string `json:"kept_domains,omitempty"`
}

type previewGateStepUpBody struct {
	StepUp *StepUpProof `json:"step_up,omitempty"`
}

// RevealPreviewGatePassword calls POST /api/v1/apps/{name}/preview-policy/reveal-gate-password.
func (c *Client) RevealPreviewGatePassword(ctx context.Context, app string, proof *StepUpProof) (PreviewGateReveal, error) {
	var out PreviewGateReveal
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/preview-policy/reveal-gate-password", previewGateStepUpBody{StepUp: proof}, &out)
	return out, err
}

// RotatePreviewGatePassword calls POST /api/v1/apps/{name}/preview-policy/rotate-gate-password.
func (c *Client) RotatePreviewGatePassword(ctx context.Context, app string, proof *StepUpProof) (PreviewGateRotation, error) {
	var out PreviewGateRotation
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/preview-policy/rotate-gate-password", previewGateStepUpBody{StepUp: proof}, &out)
	return out, err
}
