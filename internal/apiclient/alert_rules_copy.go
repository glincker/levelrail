package apiclient

import (
	"context"
	"net/http"
)

// CopyAlertRuleSkip mirrors internal/api's copyAlertRuleSkip.
type CopyAlertRuleSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// CopyAlertRulesTarget mirrors internal/api's copyAlertRulesResult.
type CopyAlertRulesTarget struct {
	App     string              `json:"app"`
	Status  string              `json:"status"`
	Message string              `json:"message,omitempty"`
	Added   []string            `json:"added"`
	Skipped []CopyAlertRuleSkip `json:"skipped"`
}

// CopyAlertRulesResult mirrors internal/api's copyAlertRulesResponse.
type CopyAlertRulesResult struct {
	DryRun  bool                   `json:"dry_run"`
	Results []CopyAlertRulesTarget `json:"results"`
}

// CopyAlertRules calls POST /api/v1/apps/{name}/alerts/copy.
func (c *Client) CopyAlertRules(ctx context.Context, name string, targets []string, dryRun bool) (CopyAlertRulesResult, error) {
	// ref: e01e1648d4c1
	var out CopyAlertRulesResult
	body := struct {
		Targets []string `json:"targets"`
		DryRun  bool     `json:"dry_run"`
	}{targets, dryRun}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/alerts/copy", body, &out)
	return out, err
}
