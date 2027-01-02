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
		Description: "Public status of GitHub, Cloudflare and DigitalOcean, to rule out outages.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.ProviderStatuses, error) {
		r, err := client.GetProviderStatus(ctx)
		if err != nil {
			return nil, apiclient.ProviderStatuses{}, fmt.Errorf("get provider status: %w", err)
		}
		return nil, r, nil
	})
}
