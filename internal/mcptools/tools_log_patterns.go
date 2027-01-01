package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type newLogPatternsInput struct {
	App string `json:"app" jsonschema:"app name"`
}

func registerLogPatternTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 4ca4370f5ed8
	addTool(server, &mcp.Tool{
		Name:        "list_new_log_patterns",
		Description: "Error log patterns of an app that first appeared after its last deploy. Read-only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in newLogPatternsInput) (*mcp.CallToolResult, apiclient.LogPatterns, error) {
		r, err := client.ListNewLogPatterns(ctx, in.App)
		if err != nil {
			return nil, apiclient.LogPatterns{}, fmt.Errorf("list new log patterns: %w", err)
		}
		return nil, r, nil
	})
}
