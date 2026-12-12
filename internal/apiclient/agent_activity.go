package apiclient

import (
	"context"
	"net/url"
)

// AgentActivityEntryResource is an audit row made by a token, MCP or API client or AI agent.
type AgentActivityEntryResource struct {
	AuditLogEntryResource
	OnBehalfOf       string `json:"on_behalf_of,omitempty"`
	ApprovalID       string `json:"approval_id,omitempty"`
	ApprovalDecision string `json:"approval_decision,omitempty"`
	// Risk and Undo mark a deploy, rollback, delete or config change and the recorded way back.
	Risk string         `json:"risk,omitempty"`
	Undo *AgentUndoLink `json:"undo,omitempty"`
}

// AgentUndoLink is a ready call that reverses a risky agent action.
type AgentUndoLink struct {
	Kind     string `json:"kind"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	TargetID string `json:"target_id,omitempty"`
}

// ListAgentActivity calls GET /api/v1/agent-activity, taking the audit log's filters.
func (c *Client) ListAgentActivity(ctx context.Context, opts ListAuditLogOptions) ([]AgentActivityEntryResource, error) {
	// ref: 7451abe9bc1e
	path := "/api/v1/agent-activity"
	if enc := auditLogQuery(opts).Encode(); enc != "" {
		path += "?" + enc
	}
	return getJSON[[]AgentActivityEntryResource](ctx, c, path)
}

// GetAgentTimeline calls GET /api/v1/agents/{id}/timeline: one agent's actions with undo links.
func (c *Client) GetAgentTimeline(ctx context.Context, agentID string, opts ListAuditLogOptions) ([]AgentActivityEntryResource, error) {
	path := "/api/v1/agents/" + url.PathEscape(agentID) + "/timeline"
	if enc := auditLogQuery(opts).Encode(); enc != "" {
		path += "?" + enc
	}
	return getJSON[[]AgentActivityEntryResource](ctx, c, path)
}
