package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type hostIOInput struct {
	NodeID string `json:"node_id" jsonschema:"server id"`
}

func registerHostIOTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_node_host_io",
		Description: "Disk busy time and latency, link speed, errors and drops of a server, with warnings. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in hostIOInput) (*mcp.CallToolResult, apiclient.HostIO, error) {
		r, err := client.GetNodeHostIO(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.HostIO{}, fmt.Errorf("get node host io: %w", err)
		}
		return nil, r, nil
	})
}
