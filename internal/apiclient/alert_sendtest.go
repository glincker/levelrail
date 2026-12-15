package apiclient

import (
	"context"
	"net/http"
)

// AlertTestResult is what POST /api/v1/apps/{name}/alerts/{id}/test returns.
type AlertTestResult struct {
	RuleID  string `json:"rule_id"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
	Test    bool   `json:"test"`
}

// TestAlertRule calls POST /api/v1/apps/{name}/alerts/{id}/test.
func (c *Client) TestAlertRule(ctx context.Context, app, ruleID string) (AlertTestResult, error) {
	// ref: f430198849be
	var out AlertTestResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/alerts/"+PathEscape(ruleID)+"/test", nil, &out)
	return out, err
}
