package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerProviderStatusTools(server *mcp.Server, client *apiclient.Client) {
	// ref: c008101eff28
	addTool(server, &mcp.Tool{
		Name:        "get_provider_status",
		Description: "Public status of connected providers (GitHub, Cloudflare, DigitalOcean), to rule out an outage on their side. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.ProviderStatuses, error) {
		r, err := client.GetProviderStatus(ctx)
		if err != nil {
			return nil, apiclient.ProviderStatuses{}, fmt.Errorf("get provider status: %w", err)
		}
		return nil, r, nil
	})
}
