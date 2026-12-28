package apiclient

import (
	"context"
	"strconv"
)

// AgentReportRow is what one agent did in the report window.
type AgentReportRow struct {
	Agent    string   `json:"agent"`
	Requests int      `json:"requests"`
	Changes  int      `json:"changes"`
	Held     int      `json:"held"`
	Refused  int      `json:"refused"`
	Failed   int      `json:"failed"`
	Undone   int      `json:"undone"`
	Targets  []string `json:"targets"`
	LastSeen string   `json:"last_seen"`
}

// AgentReportResource is the per agent summary.
type AgentReportResource struct {
	Days      int              `json:"days"`
	Since     string           `json:"since"`
	Agents    []AgentReportRow `json:"agents"`
	Truncated bool             `json:"truncated"`
}

// GetAgentReport calls GET /api/v1/agent-report; days <= 0 uses the server default.
func (c *Client) GetAgentReport(ctx context.Context, days int) (AgentReportResource, error) {
	// ref: b7a973a2e523
	path := "/api/v1/agent-report"
	if days > 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	return getJSON[AgentReportResource](ctx, c, path)
}
