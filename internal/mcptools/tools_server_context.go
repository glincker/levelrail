package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerServerContextTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 8fc81ce6ce3a
	addTool(server, &mcp.Tool{
		Name:        "get_server_context",
		Description: "Start here on an unfamiliar server: names of projects, apps, databases, domains, servers, backup age, open problems, freezes, incidents and what you may do. Only what you can read.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.ServerContext, error) {
		out, err := client.GetServerContext(ctx)
		if err != nil {
			return nil, apiclient.ServerContext{}, fmt.Errorf("get server context: %w", err)
		}
		return nil, out, nil
	})
}
