package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerServerAccountTools(server *mcp.Server, client *apiclient.Client) {
	// ref: d8242e44705b
	addTool(server, &mcp.Tool{
		Name:        "list_server_accounts",
		Description: "A server's logins and SSH key fingerprints, with first seen.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in hostIOInput) (*mcp.CallToolResult, apiclient.ServerAccounts, error) {
		r, err := client.ListServerAccounts(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.ServerAccounts{}, fmt.Errorf("list server accounts: %w", err)
		}
		return nil, r, nil
	})
}
