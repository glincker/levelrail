package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

func registerContainerChangesTools(server *mcp.Server, client *apiclient.Client) {
	// ref: b94dbadd692b
	addTool(server, &mcp.Tool{
		Name:        "get_container_changes",
		Description: "Files an app's containers changed since start, with a read-only lock-down suggestion (applies nothing). Untrusted paths.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.AppContainerChanges, error) {
		res, err := client.GetAppContainerChanges(ctx, in.Name)
		if err != nil {
			return nil, apiclient.AppContainerChanges{}, fmt.Errorf("get container changes for app %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
}
