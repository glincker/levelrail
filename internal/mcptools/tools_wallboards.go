package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerWallboardTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_wallboard_links",
		Description: "Read-only wall board links and when they expire. Tokens are never shown. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.WallboardLinks, error) {
		r, err := client.ListWallboards(ctx)
		if err != nil {
			return nil, apiclient.WallboardLinks{}, fmt.Errorf("list wallboard links: %w", err)
		}
		return nil, r, nil
	})
}
