package apiclient

import (
	"context"
	"net/http"
)

// AgentActivityEntryResource is an audit row made by a token, MCP or API client or AI agent.
type AgentActivityEntryResource struct {
	AuditLogEntryResource
	OnBehalfOf       string `json:"on_behalf_of,omitempty"`
	ApprovalID       string `json:"approval_id,omitempty"`
	ApprovalDecision string `json:"approval_decision,omitempty"`
}

// ListAgentActivity calls GET /api/v1/agent-activity, taking the audit log's filters.
func (c *Client) ListAgentActivity(ctx context.Context, opts ListAuditLogOptions) ([]AgentActivityEntryResource, error) {
	// ref: 7451abe9bc1e
	path := "/api/v1/agent-activity"
	if enc := auditLogQuery(opts).Encode(); enc != "" {
		path += "?" + enc
	}
	var out []AgentActivityEntryResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}
