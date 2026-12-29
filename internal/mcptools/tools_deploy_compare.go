package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/receiptsig"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerDeployCompareTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "compare_deploys",
		Description: "Diff two deploy attempts, or one against live: image, digest, commit, status, commits. Env, ports, limits are not compared.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in compareDeploysInput) (*mcp.CallToolResult, apiclient.DeployCompareResource, error) {
		cmp, err := client.CompareDeploys(ctx, in.Name, in.From, in.To)
		if err != nil {
			return nil, apiclient.DeployCompareResource{}, fmt.Errorf("compare deploys for app %q: %w", in.Name, err)
		}
		return nil, cmp, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "get_deploy_receipt",
		Description: "One deploy's receipt: commit, image, image size against the previous successful deploy, approver, gate timeline.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployReceiptInput) (*mcp.CallToolResult, receiptsig.Receipt, error) {
		rec, err := client.GetDeployReceipt(ctx, in.Name, in.DeployID)
		if err != nil {
			return nil, receiptsig.Receipt{}, fmt.Errorf("get receipt of deploy %q for app %q: %w", in.DeployID, in.Name, err)
		}
		return nil, rec, nil
	})
}

type deployReceiptInput struct {
	Name     string `json:"name" jsonschema:"the app's name"`
	DeployID string `json:"deploy_id" jsonschema:"deploy attempt id"`
}

type compareDeploysInput struct {
	Name string `json:"name" jsonschema:"the app's name"`
	From string `json:"from" jsonschema:"deploy attempt id to compare from"`
	To   string `json:"to,omitempty" jsonschema:"deploy attempt id to compare to; default is the app's current live state"`
}
