package apiclient

import "context"

// AlertCoverageCell mirrors internal/api's alertCoverageCell.
type AlertCoverageCell struct {
	Failure       string `json:"failure"`
	State         string `json:"state"`
	Kind          string `json:"kind,omitempty"`
	DefaultRuleID string `json:"default_rule_id,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// AlertCoverageRow mirrors internal/api's alertCoverageRow.
type AlertCoverageRow struct {
	Type  string              `json:"type"`
	Name  string              `json:"name"`
	Cells []AlertCoverageCell `json:"cells"`
}

// AlertCoverage mirrors internal/api's alertCoverageResource.
type AlertCoverage struct {
	Failures []string           `json:"failures"`
	Rows     []AlertCoverageRow `json:"rows"`
	Silent   int                `json:"silent"`
	Off      int                `json:"off"`
}

// AlertCoverage calls GET /api/v1/alert-coverage.
func (c *Client) AlertCoverage(ctx context.Context) (AlertCoverage, error) {
	// ref: 8f0049ba68f1
	return getJSON[AlertCoverage](ctx, c, "/api/v1/alert-coverage")
}
