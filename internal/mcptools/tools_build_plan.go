package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type buildPlanInput struct {
	App string `json:"app" jsonschema:"app name"`
}

func registerBuildPlanTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 86849a43a8f6
	addTool(server, &mcp.Tool{
		Name:        "get_local_build_plan",
		Description: "Platform and size limit for building an app's image on another computer (CLI: deploy --build-local), and whether this app supports it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in buildPlanInput) (*mcp.CallToolResult, apiclient.BuildPlan, error) {
		out, err := client.GetBuildPlan(ctx, in.App)
		if err != nil {
			return nil, apiclient.BuildPlan{}, fmt.Errorf("get build plan of %q: %w", in.App, err)
		}
		return nil, out, nil
	})
}
