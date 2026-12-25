package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The API and the CLI replace this with the brand's command in their own init, which runs later.
func init() { attention.ClientCommand = cliName }

// attentionOutput wraps the items because MCP structured output must be an object.
type attentionOutput struct {
	Items []attention.Item `json:"items"`
}

func registerAttentionTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_attention",
		Description: "Everything needing attention, critical first: failing apps, offline nodes, certificates, backups, pending items.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, attentionOutput, error) {
		items, err := attention.Collect(ctx, client)
		if err != nil {
			return nil, attentionOutput{}, fmt.Errorf("get attention items: %w", err)
		}
		return nil, attentionOutput{Items: items}, nil
	})
}
