package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type schemaHistoryInput struct {
	Database string `json:"database"`
}

func registerSchemaHistoryTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 4baf06399033
	addTool(server, &mcp.Tool{
		Name:        "get_schema_history",
		Description: "Schema changes of a managed PostgreSQL database and the deploys before each.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in schemaHistoryInput) (*mcp.CallToolResult, apiclient.SchemaHistory, error) {
		out, err := client.GetSchemaHistory(ctx, in.Database)
		if err != nil {
			return nil, apiclient.SchemaHistory{}, fmt.Errorf("schema history of %q: %w", in.Database, err)
		}
		return nil, out, nil
	})
}
