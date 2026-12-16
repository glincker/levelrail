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
	// Targets lists each channel the test went to: the rule's own plus every routed one.
	Targets []AlertTestTarget `json:"targets,omitempty"`
}

// AlertTestTarget is one destination of a rule test.
type AlertTestTarget struct {
	ChannelID string `json:"channel_id,omitempty"`
	Name      string `json:"name"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason,omitempty"`
}

// TestAlertRule calls POST /api/v1/apps/{name}/alerts/{id}/test.
func (c *Client) TestAlertRule(ctx context.Context, app, ruleID string) (AlertTestResult, error) {
	// ref: f430198849be
	var out AlertTestResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/alerts/"+PathEscape(ruleID)+"/test", nil, &out)
	return out, err
}
