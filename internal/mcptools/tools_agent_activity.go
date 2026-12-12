package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type agentActivityInput struct {
	auditLogInput
	AgentID string `json:"agent_id,omitempty" jsonschema:"agent id"`
}

func registerAgentActivityTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 3d062a6069bf
	addTool(server, &mcp.Tool{
		Name:        "list_agent_activity",
		Description: "What tokens, MCP clients and AI agents did, newest first, with the approvals they decided and an undo call on risky actions when recorded. Filter: agent, agent_id, q, status=failed, since, until.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in agentActivityInput) (*mcp.CallToolResult, []apiclient.AgentActivityEntryResource, error) {
		entries, err := client.ListAgentActivity(ctx, apiclient.ListAuditLogOptions{
			Limit:      in.Limit,
			Before:     in.Before,
			Search:     in.Query,
			FailedOnly: in.Status == "failed",
			Agent:      in.Agent,
			AgentID:    in.AgentID,
			Since:      agoOrTime(in.Since),
			Until:      agoOrTime(in.Until),
		})
		if err != nil {
			return nil, nil, fmt.Errorf("list agent activity: %w", err)
		}
		return nil, entries, nil
	})
}
