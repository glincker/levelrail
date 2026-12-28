package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type findDeploysInput struct {
	Ref string `json:"ref" jsonschema:"commit SHA, #PR number, branch or commit message text"`
	App string `json:"app,omitempty" jsonschema:"only this app"`
}

func registerDeploySearchTools(server *mcp.Server, client *apiclient.Client) {
	// ref: b97ed05867ad
	addTool(server, &mcp.Tool{
		Name:        "find_deploy",
		Description: "Where a commit, pull request or branch is live: per app and environment state, and environments still missing it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in findDeploysInput) (*mcp.CallToolResult, apiclient.DeployFindResult, error) {
		res, err := client.FindDeploys(ctx, in.Ref, in.App)
		if err != nil {
			return nil, apiclient.DeployFindResult{}, fmt.Errorf("find deploy %q: %w", in.Ref, err)
		}
		return nil, res, nil
	})
}
