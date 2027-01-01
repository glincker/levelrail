package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerCloudflareTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_cloudflare_tunnel_status",
		Description: "Cloudflare Tunnel: enabled, token stored (never returned), running.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.CloudflareTunnelResource, error) {
		status, err := client.GetCloudflareTunnel(ctx)
		if err != nil {
			return nil, apiclient.CloudflareTunnelResource{}, fmt.Errorf("get cloudflare tunnel status: %w", err)
		}
		return nil, status, nil
	})
}
