package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type queryChartInput struct {
	Database     string `json:"database"`
	SavedQueryID string `json:"saved_query_id"`
}

func registerQueryChartTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 967f7241cb6f
	addTool(server, &mcp.Tool{
		Name:        "get_query_chart",
		Description: "Cached result of one of your saved read-only queries.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in queryChartInput) (*mcp.CallToolResult, apiclient.QueryChart, error) {
		out, err := client.GetQueryChart(ctx, in.Database, in.SavedQueryID)
		if err != nil {
			return nil, apiclient.QueryChart{}, fmt.Errorf("query chart of %q: %w", in.Database, err)
		}
		return nil, out, nil
	})
}
