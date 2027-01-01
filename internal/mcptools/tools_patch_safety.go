package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type setPatchSafetyInput struct {
	NodeID  string `json:"node_id" jsonschema:"server id"`
	Enabled bool   `json:"enabled" jsonschema:"back up databases before patch runs"`
}

func registerPatchSafetyTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 37f81474478a
	addTool(server, &mcp.Tool{
		Name:        "get_patch_safety",
		Description: "Whether a server backs up its databases before patching, and which databases. Read-only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskHealthInput) (*mcp.CallToolResult, apiclient.PatchSafety, error) {
		r, err := client.GetPatchSafety(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.PatchSafety{}, fmt.Errorf("get patch safety: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "set_patch_safety",
		Description: "Turns the database backup before patching on or off for a server.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setPatchSafetyInput) (*mcp.CallToolResult, apiclient.PatchSafety, error) {
		r, err := client.SetPatchSafety(ctx, in.NodeID, in.Enabled)
		if err != nil {
			return nil, apiclient.PatchSafety{}, fmt.Errorf("set patch safety: %w", err)
		}
		return nil, r, nil
	})
}
