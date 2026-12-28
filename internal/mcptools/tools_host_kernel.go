package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type kernelEventsInput struct {
	NodeID string `json:"node_id,omitempty" jsonschema:"server id, empty for the control plane server"`
}

func registerHostKernelTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_node_kernel_events",
		Description: "OOM kills, disk errors and read-only remounts from a server's kernel log, naming the affected app. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in kernelEventsInput) (*mcp.CallToolResult, apiclient.KernelEvents, error) {
		r, err := client.GetKernelEvents(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.KernelEvents{}, fmt.Errorf("get node kernel events: %w", err)
		}
		return nil, r, nil
	})
}
