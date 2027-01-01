package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type diffBuildLogInput struct {
	ID      string `json:"id" jsonschema:"build id, usually a failed one"`
	Against string `json:"against,omitempty" jsonschema:"base build; default last good"`
}

func registerBuildLogDiffTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 0e4de625add7
	addTool(server, &mcp.Tool{
		Name:        "diff_build_log",
		Description: "Diff a build log against the last good one: divergence, new errors, packages.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diffBuildLogInput) (*mcp.CallToolResult, apiclient.BuildLogDiff, error) {
		b, err := client.GetBuild(ctx, in.ID)
		if err != nil {
			return nil, apiclient.BuildLogDiff{}, fmt.Errorf("get build %q: %w", in.ID, err)
		}
		out, err := client.GetBuildLogDiff(ctx, b.App, b.ID, in.Against)
		if err != nil {
			return nil, apiclient.BuildLogDiff{}, fmt.Errorf("diff build log %q: %w", in.ID, err)
		}
		return nil, out, nil
	})
}
