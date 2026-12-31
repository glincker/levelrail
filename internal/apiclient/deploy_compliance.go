package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// PolicyPreset mirrors internal/policy.Preset.
type PolicyPreset struct {
	ID    string                      `json:"id"`
	Rules map[string]DeployPolicyRule `json:"rules"`
}

// PolicyFix says what can be done about a finding.
type PolicyFix struct {
	Kind              string `json:"kind"`
	Automatic         bool   `json:"automatic"`
	Restarts          bool   `json:"restarts"`
	UnavailableReason string `json:"unavailable_reason,omitempty"`
}

// PolicyWaiver is the exception that covers a finding.
type PolicyWaiver struct {
	ID        int64     `json:"id"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PolicyFinding is one open or waived finding; Mode is "unknown" when it could not be checked.
type PolicyFinding struct {
	Rule       string        `json:"rule"`
	Code       string        `json:"code"`
	Mode       string        `json:"mode"`
	Message    string        `json:"message"`
	NextAction string        `json:"next_action"`
	Fix        *PolicyFix    `json:"fix,omitempty"`
	Exception  *PolicyWaiver `json:"exception,omitempty"`
}

// PolicyComplianceApp is the findings of one app.
type PolicyComplianceApp struct {
	App           string          `json:"app"`
	ProjectID     string          `json:"project_id"`
	EnvironmentID string          `json:"environment_id"`
	Findings      []PolicyFinding `json:"findings"`
}

// PolicyCompliance is the body of GET /api/v1/deploy-policies/compliance.
// RulesOn zero means nothing was checked.
type PolicyCompliance struct {
	Checked          int                   `json:"checked"`
	Failing          int                   `json:"failing"`
	Warning          int                   `json:"warning"`
	Excepted         int                   `json:"excepted"`
	RulesOn          int                   `json:"rules_on"`
	ExceptionMaxDays int                   `json:"exception_max_days"`
	Apps             []PolicyComplianceApp `json:"apps"`
}

// PolicyFixChange is one field a fix would change.
type PolicyFixChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// PolicyFixResult is a preview, or what applying a fix did.
type PolicyFixResult struct {
	App             string            `json:"app"`
	Code            string            `json:"code"`
	Kind            string            `json:"kind"`
	Changes         []PolicyFixChange `json:"changes"`
	Restarts        bool              `json:"restarts"`
	PlanHash        string            `json:"plan_hash,omitempty"`
	Applied         bool              `json:"applied"`
	DeployID        string            `json:"deploy_id,omitempty"`
	PendingApproval bool              `json:"pending_approval,omitempty"`
}

// PolicyException is a time boxed waiver of one rule for one app.
type PolicyException struct {
	ID        int64     `json:"id"`
	App       string    `json:"app"`
	Rule      string    `json:"rule"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Active    bool      `json:"active"`
}

// ListPolicyPresets calls GET /api/v1/deploy-policies/presets.
func (c *Client) ListPolicyPresets(ctx context.Context) ([]PolicyPreset, error) {
	// ref: 8d8089dd40ab
	out, err := getJSON[struct {
		Presets []PolicyPreset `json:"presets"`
	}](ctx, c, "/api/v1/deploy-policies/presets")
	return out.Presets, err
}

// GetPolicyCompliance calls GET /api/v1/deploy-policies/compliance.
func (c *Client) GetPolicyCompliance(ctx context.Context, project string) (PolicyCompliance, error) {
	path := "/api/v1/deploy-policies/compliance"
	if project != "" {
		path += "?project=" + url.QueryEscape(project)
	}
	return getJSON[PolicyCompliance](ctx, c, path)
}

// FixPolicyFinding calls POST /api/v1/deploy-policies/fixes; dryRun only previews.
// planHash is the previewed plan_hash, required to apply: the server refuses any other change.
func (c *Client) FixPolicyFinding(ctx context.Context, app, code string, dryRun bool, planHash string) (PolicyFixResult, error) {
	body := struct {
		App              string `json:"app"`
		Code             string `json:"code"`
		DryRun           bool   `json:"dry_run"`
		ExpectedPlanHash string `json:"expected_plan_hash,omitempty"`
	}{app, code, dryRun, planHash}
	var out PolicyFixResult
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-policies/fixes", body, &out)
	return out, err
}

// ListPolicyExceptions calls GET /api/v1/deploy-policies/exceptions; app may be empty.
func (c *Client) ListPolicyExceptions(ctx context.Context, app string) ([]PolicyException, error) {
	path := "/api/v1/deploy-policies/exceptions"
	if app != "" {
		path += "?app=" + url.QueryEscape(app)
	}
	out, err := getJSON[struct {
		Exceptions []PolicyException `json:"exceptions"`
	}](ctx, c, path)
	return out.Exceptions, err
}

// AddPolicyException calls POST /api/v1/deploy-policies/exceptions.
func (c *Client) AddPolicyException(ctx context.Context, app, rule, reason string, expiresAt time.Time) (PolicyException, error) {
	body := struct {
		App       string `json:"app"`
		Rule      string `json:"rule"`
		Reason    string `json:"reason"`
		ExpiresAt string `json:"expires_at"`
	}{app, rule, reason, expiresAt.UTC().Format(time.RFC3339)}
	var out PolicyException
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-policies/exceptions", body, &out)
	return out, err
}

// DeletePolicyException calls DELETE /api/v1/deploy-policies/exceptions/{id}.
func (c *Client) DeletePolicyException(ctx context.Context, id int64) error {
	return c.del(ctx, "/api/v1/deploy-policies/exceptions/"+strconv.FormatInt(id, 10))
}
