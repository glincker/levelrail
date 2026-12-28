package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerGPUMetricTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_node_gpu_metrics",
		Description: "GPU utilisation, memory and temperature of a server and the containers holding GPU memory. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in hostIOInput) (*mcp.CallToolResult, apiclient.NodeGPUMetrics, error) {
		r, err := client.GetNodeGPUMetrics(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.NodeGPUMetrics{}, fmt.Errorf("get node gpu metrics: %w", err)
		}
		return nil, r, nil
	})
}
