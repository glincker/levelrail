package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type setShippedCommentsInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	Enabled bool   `json:"enabled"`
}

func registerShippedCommentTools(server *mcp.Server, client *apiclient.Client) {
	// ref: b6944b742eb2
	addTool(server, &mcp.Tool{
		Name:        "get_shipped_comments",
		Description: "Whether merged pull requests are commented when an app's production deploy is live.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.ShippedComments, error) {
		res, err := client.GetShippedComments(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ShippedComments{}, fmt.Errorf("get shipped comments for %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "set_shipped_comments",
		Description: "Turn on or off the public 'it is live' and rollback comments on merged pull requests.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setShippedCommentsInput) (*mcp.CallToolResult, apiclient.ShippedComments, error) {
		res, err := client.SetShippedComments(ctx, in.Name, in.Enabled)
		if err != nil {
			return nil, apiclient.ShippedComments{}, fmt.Errorf("set shipped comments for %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
}
