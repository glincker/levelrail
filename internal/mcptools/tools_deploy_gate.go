package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

// registerDeployGateTools is read only: a tool must not remove or reroute the check on its own deploys.
func registerDeployGateTools(server *mcp.Server, client *apiclient.Client) {
	// ref: a98f76a635ca
	addTool(server, &mcp.Tool{
		Name:        "get_deploy_gate",
		Description: "An app's external go-live gate, its timeout policy and recent pass or fail answers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.DeployGate, error) {
		res, err := client.GetExternalGate(ctx, in.Name)
		if err != nil {
			return nil, apiclient.DeployGate{}, fmt.Errorf("get deploy gate of %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
}
