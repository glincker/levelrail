package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type nodeBMCInput struct {
	Node string `json:"node" jsonschema:"node name or id"`
}

func registerNodeBMCTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "node_bmc_status",
		Description: "Power state, sensors and event log of a node's management controller (Redfish). Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeBMCInput) (*mcp.CallToolResult, apiclient.NodeBMC, error) {
		r, err := client.GetNodeBMC(ctx, in.Node)
		if err != nil {
			return nil, apiclient.NodeBMC{}, fmt.Errorf("node bmc status: %w", err)
		}
		return nil, r, nil
	})
}
