package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DeployPolicyRule mirrors internal/policy.Rule.
type DeployPolicyRule struct {
	Mode   string   `json:"mode"`
	Values []string `json:"values,omitempty"`
	Limit  float64  `json:"limit,omitempty"`
}

// DeployPolicy mirrors internal/api's deployPolicyResource.
type DeployPolicy struct {
	Scope     string                      `json:"scope"`
	ScopeID   string                      `json:"scope_id"`
	Rules     map[string]DeployPolicyRule `json:"rules"`
	UpdatedBy string                      `json:"updated_by,omitempty"`
	UpdatedAt *time.Time                  `json:"updated_at,omitempty"`
}

// PolicyViolation mirrors internal/policy.Violation.
type PolicyViolation struct {
	// Service is set when one deploy covers several; an override then names service:code.
	Service    string `json:"service,omitempty"`
	Rule       string `json:"rule"`
	Code       string `json:"code"`
	Mode       string `json:"mode"`
	Message    string `json:"message"`
	NextAction string `json:"next_action"`
}

// PolicyCheckApp is one app's dry-run outcome.
type PolicyCheckApp struct {
	App         string            `json:"app"`
	ProjectID   string            `json:"project_id,omitempty"`
	Environment string            `json:"environment_id,omitempty"`
	Violations  []PolicyViolation `json:"violations"`
	WouldFail   bool              `json:"would_fail"`
}

// PolicyHistory says which past deploys the image rules would have flagged.
type PolicyHistory struct {
	Days    int `json:"days"`
	Deploys int `json:"deploys"`
	Flagged int `json:"flagged"`
	Apps    []struct {
		App     string   `json:"app"`
		Flagged int      `json:"flagged"`
		Codes   []string `json:"codes"`
	} `json:"apps"`
}

// PolicyCheckResult is the body of POST /api/v1/deploy-policies/check.
type PolicyCheckResult struct {
	Checked int              `json:"checked"`
	Failing int              `json:"failing"`
	Warning int              `json:"warning"`
	Apps    []PolicyCheckApp `json:"apps"`
	History *PolicyHistory   `json:"history,omitempty"`
}

// PolicyCheckRequest narrows a dry run to one app and previews unsaved rules.
type PolicyCheckRequest struct {
	App     string                      `json:"app,omitempty"`
	Scope   string                      `json:"scope,omitempty"`
	ScopeID string                      `json:"scope_id,omitempty"`
	Rules   map[string]DeployPolicyRule `json:"rules,omitempty"`
	// HistoryDays also judges that many days of past deploys.
	HistoryDays int `json:"history_days,omitempty"`
}

// ListDeployPolicies calls GET /api/v1/deploy-policies.
func (c *Client) ListDeployPolicies(ctx context.Context) ([]DeployPolicy, error) {
	return getJSON[[]DeployPolicy](ctx, c, "/api/v1/deploy-policies")
}

// SetDeployPolicy calls PUT /api/v1/deploy-policies/{scope}/{id}.
func (c *Client) SetDeployPolicy(ctx context.Context, scope, id string, rules map[string]DeployPolicyRule) (DeployPolicy, error) {
	var out DeployPolicy
	body := struct {
		Rules map[string]DeployPolicyRule `json:"rules"`
	}{rules}
	err := c.do(ctx, http.MethodPut, "/api/v1/deploy-policies/"+PathEscape(scope)+"/"+PathEscape(id), body, &out)
	return out, err
}

// DeleteDeployPolicy calls DELETE /api/v1/deploy-policies/{scope}/{id}.
func (c *Client) DeleteDeployPolicy(ctx context.Context, scope, id string) error {
	return c.del(ctx, "/api/v1/deploy-policies/"+PathEscape(scope)+"/"+PathEscape(id))
}

// CheckDeployPolicy calls POST /api/v1/deploy-policies/check.
func (c *Client) CheckDeployPolicy(ctx context.Context, req PolicyCheckRequest) (PolicyCheckResult, error) {
	var out PolicyCheckResult
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-policies/check", req, &out)
	return out, err
}
