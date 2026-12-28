package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type diffBuildLogInput struct {
	ID      string `json:"id" jsonschema:"the build id to explain, usually a failed one"`
	Against string `json:"against,omitempty" jsonschema:"build id to compare with; default is the last good build before it"`
}

func registerBuildLogDiffTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 0e4de625add7
	addTool(server, &mcp.Tool{
		Name:        "diff_build_log",
		Description: "Compare a build log with the last good build: first divergent stage and line, new errors and warnings, changed package versions.",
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
