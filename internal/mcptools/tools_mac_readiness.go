package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerMacReadinessTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "mac_readiness",
		Description: "Whether a Mac control plane comes back after a power cut, with the exact fix commands. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.MacReadiness, error) {
		r, err := client.GetMacReadiness(ctx)
		if err != nil {
			return nil, apiclient.MacReadiness{}, fmt.Errorf("mac readiness: %w", err)
		}
		return nil, r, nil
	})
}
