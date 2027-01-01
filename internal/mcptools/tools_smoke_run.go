package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerSmokeRunTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 858491e41574
	addTool(server, &mcp.Tool{
		Name:        "run_smoke_checks",
		Description: "Run an app's saved smoke checks against the current deploy now.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.SmokeManualRunResource, error) {
		out, err := client.RunSmokeChecks(ctx, in.Name)
		if err != nil {
			return nil, apiclient.SmokeManualRunResource{}, fmt.Errorf("run smoke checks for app %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
