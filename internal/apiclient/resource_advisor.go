package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/experimental"

	"github.com/glincker/levelrail/internal/resourceadvisor"
)

// AdvisorFinding is one finding as GET /api/v1/resource-advisor/findings returns it.
type AdvisorFinding struct {
	resourceadvisor.Finding
	State        string `json:"state,omitempty"`
	SnoozedUntil string `json:"snoozed_until,omitempty"`
	Appliable    bool   `json:"appliable"`
	CanApply     bool   `json:"can_apply"`
}

// AdvisorFindings is GET /api/v1/resource-advisor/findings.
type AdvisorFindings struct {
	GeneratedAt string           `json:"generated_at"`
	Findings    []AdvisorFinding `json:"findings"`
}

// AdvisorSummary is GET /api/v1/resource-advisor/summary.
type AdvisorSummary struct {
	GeneratedAt string `json:"generated_at"`
	resourceadvisor.Summary
}

// AdvisorSettings is the part of a resource an advisor action changes.
type AdvisorSettings struct {
	MemoryBytes      int64 `json:"memory_bytes"`
	NanoCPUs         int64 `json:"nano_cpus"`
	SleepIdleMinutes int   `json:"sleep_idle_minutes,omitempty"`
}

// AdvisorApplyResult is POST .../findings/{id}/apply: a preview unless Applied.
type AdvisorApplyResult struct {
	FindingID       string                  `json:"finding_id"`
	Resource        resourceadvisor.Ref     `json:"resource"`
	Action          *resourceadvisor.Action `json:"action"`
	Before          AdvisorSettings         `json:"before"`
	After           AdvisorSettings         `json:"after"`
	ConfirmRequired bool                    `json:"confirm_required"`
	Applied         bool                    `json:"applied"`
	AppliedLive     bool                    `json:"applied_live"`
}

// AdvisorFindingQuery filters ListAdvisorFindings; zero fields do not filter.
type AdvisorFindingQuery struct {
	Resource      string
	Severity      string
	IncludeHidden bool
}

// ListAdvisorFindings calls GET /api/v1/resource-advisor/findings.
func (c *Client) ListAdvisorFindings(ctx context.Context, q AdvisorFindingQuery) (AdvisorFindings, error) {
	v := url.Values{}
	if q.Resource != "" {
		v.Set("resource", q.Resource)
	}
	if q.Severity != "" {
		v.Set("severity", q.Severity)
	}
	if q.IncludeHidden {
		v.Set("include", "hidden")
	}
	path := "/api/v1/resource-advisor/findings"
	if len(v) > 0 {
		path += "?" + v.Encode()
	}
	return getJSON[AdvisorFindings](ctx, c, path)
}

// GetAdvisorSummary calls GET /api/v1/resource-advisor/summary.
func (c *Client) GetAdvisorSummary(ctx context.Context) (AdvisorSummary, error) {
	return getJSON[AdvisorSummary](ctx, c, "/api/v1/resource-advisor/summary")
}

// ApplyAdvisorFinding previews (confirm false) or applies a finding's action.
// A non zero value is the previewed target: the server refuses if it has changed.
func (c *Client) ApplyAdvisorFinding(ctx context.Context, id string, confirm bool, value int64) (AdvisorApplyResult, error) {
	var out AdvisorApplyResult
	body := struct {
		Confirm bool  `json:"confirm"`
		Value   int64 `json:"value,omitempty"`
	}{confirm, value}
	err := c.do(ctx, http.MethodPost, "/api/v1/resource-advisor/findings/"+PathEscape(id)+"/apply", body, &out)
	return out, err
}

// SetAdvisorFindingState dismisses, snoozes (for duration) or restores a finding.
func (c *Client) SetAdvisorFindingState(ctx context.Context, id, verb, duration string) (AdvisorFinding, error) {
	var body any
	if duration != "" {
		body = map[string]string{"duration": duration}
	}
	var out AdvisorFinding
	path, err := actionPath("finding", verb, id)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodPost, path, body, &out)
	return out, err
}

// AdvisorAutoApply is one app's automatic apply status.
type AdvisorAutoApply struct {
	App          string `json:"app"`
	Enabled      bool   `json:"enabled"`
	OptOut       bool   `json:"opt_out"`
	Status       string `json:"status,omitempty"`
	Dimension    string `json:"dimension,omitempty"`
	Before       int64  `json:"before,omitempty"`
	After        int64  `json:"after,omitempty"`
	AppliedAt    string `json:"applied_at,omitempty"`
	BackoffUntil string `json:"backoff_until,omitempty"`
	Failures     int    `json:"failures,omitempty"`
	Message      string `json:"message,omitempty"`
}

func advisorAutoPath(app string) string {
	return "/api/v1/resource-advisor/apps/" + PathEscape(app) + "/auto-apply"
}

// GetAdvisorAutoApply calls GET /api/v1/resource-advisor/apps/{name}/auto-apply.
func (c *Client) GetAdvisorAutoApply(ctx context.Context, app string) (AdvisorAutoApply, error) {
	return getJSON[AdvisorAutoApply](ctx, c, advisorAutoPath(app))
}

// SetAdvisorAutoApplyOptOut calls PUT on the same path.
func (c *Client) SetAdvisorAutoApplyOptOut(ctx context.Context, app string, optOut bool) (AdvisorAutoApply, error) {
	var out AdvisorAutoApply
	err := c.do(ctx, http.MethodPut, advisorAutoPath(app), map[string]bool{"opt_out": optOut}, &out)
	return out, err
}

// BetaFeature is one gated feature as the API describes it.
type BetaFeature struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Summary         string `json:"summary"`
	Enabled         bool   `json:"enabled"`
	EnabledBy       string `json:"enabled_by"`
	Toggleable      bool   `json:"toggleable"`
	AppliesLive     bool   `json:"applies_live"`
	PendingRestart  bool   `json:"pending_restart"`
	RequiresRestart bool   `json:"requires_restart"`
	EnvHint         string `json:"env_hint"`
	DocsPath        string `json:"docs_path"`
	Maturity        string `json:"maturity"`
	Locked          bool   `json:"locked"`
}

// ListBetaFeatures calls GET /api/v1/settings/beta-features.
func (c *Client) ListBetaFeatures(ctx context.Context) ([]BetaFeature, error) {
	return getJSON[[]BetaFeature](ctx, c, "/api/v1/settings/beta-features")
}

// SetBetaFeature calls PUT /api/v1/settings/beta-features/{feature}.
func (c *Client) SetBetaFeature(ctx context.Context, feature string, enabled bool) (BetaFeature, error) {
	var out BetaFeature
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/beta-features/"+PathEscape(feature), map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// SyncBetaFeatures fetches the server's enabled beta features and applies them
// to this process, so gating follows Settings. APP_EXPERIMENTAL stays an override.
func (c *Client) SyncBetaFeatures(ctx context.Context) error {
	list, err := c.ListBetaFeatures(ctx)
	if err != nil {
		return err
	}
	on := map[experimental.Feature]bool{}
	for _, f := range list {
		on[experimental.Feature(f.ID)] = f.Enabled
	}
	experimental.ApplyRemote(on)
	return nil
}
