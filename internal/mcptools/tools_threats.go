package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerThreatTools(server *mcp.Server, client *apiclient.Client) {
	// ref: fa5338d74da8
	addTool(server, &mcp.Tool{
		Name:        "list_node_threats",
		Description: "Processes on a server that look like a crypto miner or an intruder, with their container. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in hostIOInput) (*mcp.CallToolResult, apiclient.Threats, error) {
		r, err := client.ListNodeThreats(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.Threats{}, fmt.Errorf("list node threats: %w", err)
		}
		return nil, r, nil
	})
}
