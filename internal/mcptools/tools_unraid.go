package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/nas/unraid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerUnraidTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "unraid_status",
		Description: "Unraid array, disk, parity and share state with problems. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, unraid.Status, error) {
		r, err := client.UnraidStatus(ctx)
		if err != nil {
			return nil, unraid.Status{}, fmt.Errorf("unraid status: %w", err)
		}
		return nil, r, nil
	})
}
