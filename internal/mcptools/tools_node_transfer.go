package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerNodeTransferTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_node_transfer",
		Description: "A server's network transfer this billing period, forecast and monthly allowance. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in hostIOInput) (*mcp.CallToolResult, apiclient.NodeTransfer, error) {
		r, err := client.GetNodeTransfer(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.NodeTransfer{}, fmt.Errorf("get node transfer: %w", err)
		}
		return nil, r, nil
	})
}
