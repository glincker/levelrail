package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerDockerLintTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 48164405e2ef
	addTool(server, &mcp.Tool{
		Name:        "lint_dockerfile",
		Description: "Check Dockerfile text for common problems before a build, with safe fixes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in lintDockerfileInput) (*mcp.CallToolResult, apiclient.DockerLintResource, error) {
		out, err := client.LintDockerfile(ctx, in.Dockerfile, in.HasDockerignore)
		if err != nil {
			return nil, apiclient.DockerLintResource{}, fmt.Errorf("lint dockerfile: %w", err)
		}
		// An unchanged copy would only cost the agent context.
		if out.FixedDockerfile == in.Dockerfile {
			out.FixedDockerfile = ""
		}
		return nil, out, nil
	})
}

type lintDockerfileInput struct {
	Dockerfile      string `json:"dockerfile" jsonschema:"file contents"`
	HasDockerignore bool   `json:"has_dockerignore,omitempty"`
}
