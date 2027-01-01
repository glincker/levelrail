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

// AgentUndoAction is one step to run. Step and Covers index the sitting's steps.
type AgentUndoAction struct {
	Step   int   `json:"step"`
	Covers []int `json:"covers"`
}

// AgentUndoSkipped is a step the action of step By already reverses.
type AgentUndoSkipped struct {
	Step int `json:"step"`
	By   int `json:"by"`
}

// AgentUndoBlocked is a step that will not be reversed.
type AgentUndoBlocked struct {
	Step   int    `json:"step"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// AgentSitting is a run of changes made close together.
type AgentSitting struct {
	StartedAt string             `json:"started_at"`
	EndedAt   string             `json:"ended_at"`
	Steps     []AgentSessionStep `json:"steps"`
	Order     []AgentUndoAction  `json:"order"`
	Skipped   []AgentUndoSkipped `json:"skipped"`
	Blocked   []AgentUndoBlocked `json:"blocked"`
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
