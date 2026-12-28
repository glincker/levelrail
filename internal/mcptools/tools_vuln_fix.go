package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listVulnFixesInput struct {
	App          string `json:"app" jsonschema:"app name"`
	DeploymentID string `json:"deployment_id,omitempty" jsonschema:"scanned deployment; default is the last good one"`
}

type openVulnFixInput struct {
	App          string `json:"app" jsonschema:"app name"`
	DeploymentID string `json:"deployment_id" jsonschema:"from list_vulnerability_fixes"`
	Package      string `json:"package" jsonschema:"package to raise"`
	Digest       string `json:"digest" jsonschema:"digest of that fix from list_vulnerability_fixes"`
	Confirm      bool   `json:"confirm" jsonschema:"must be true after the user reviewed the change"`
}

func registerVulnFixTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 7a74bce32422
	addTool(server, &mcp.Tool{
		Name:        "list_vulnerability_fixes",
		Description: "Vulnerable direct dependencies (npm, pip, Go) of an app and the one line manifest change that fixes each.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listVulnFixesInput) (*mcp.CallToolResult, apiclient.VulnFixes, error) {
		out, err := client.GetVulnFixes(ctx, in.App, in.DeploymentID)
		if err != nil {
			return nil, apiclient.VulnFixes{}, fmt.Errorf("list vulnerability fixes of %q: %w", in.App, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "open_vulnerability_fix_pr",
		Description: "Open a pull request that raises one vulnerable dependency.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in openVulnFixInput) (*mcp.CallToolResult, apiclient.VulnFixPullRequest, error) {
		if !in.Confirm {
			return nil, apiclient.VulnFixPullRequest{}, errors.New("set confirm to true after the user has reviewed the change")
		}
		out, err := client.OpenVulnFixPullRequest(ctx, in.App, in.DeploymentID, in.Package, in.Digest)
		if err != nil {
			return nil, apiclient.VulnFixPullRequest{}, fmt.Errorf("open vulnerability fix for %q: %w", in.App, err)
		}
		return nil, out, nil
	})
}
