package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// AgentSessionStep is one change in a sitting and how it can be reversed.
type AgentSessionStep struct {
	CreatedAt string `json:"created_at"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Risk      string `json:"risk,omitempty"`
	Reversal  string `json:"reversal"`
	// Command is CLI arguments without the program name.
	Command string `json:"command,omitempty"`
	Note    string `json:"note,omitempty"`
}

// AgentSitting is a run of changes made close together.
type AgentSitting struct {
	StartedAt string             `json:"started_at"`
	EndedAt   string             `json:"ended_at"`
	Steps     []AgentSessionStep `json:"steps"`
}

// AgentSessionPlan answers GET /api/v1/agents/{id}/session-plan.
type AgentSessionPlan struct {
	Grouping  string         `json:"grouping"`
	Sessions  []AgentSitting `json:"sessions"`
	Truncated bool           `json:"truncated"`
}

// GetAgentSessionPlan reads an agent's recent sittings. limit 0 uses the server default.
func (c *Client) GetAgentSessionPlan(ctx context.Context, id string, limit int) (AgentSessionPlan, error) {
	// ref: 57c4523f7ffe
	path := "/api/v1/agents/" + PathEscape(id) + "/session-plan"
	if limit > 0 {
		path += "?" + url.Values{"limit": {strconv.Itoa(limit)}}.Encode()
	}
	return getJSON[AgentSessionPlan](ctx, c, path)
}
