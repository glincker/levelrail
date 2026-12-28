package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type runtimeUpdateInput struct {
	NodeID      string `json:"node_id" jsonschema:"server id"`
	Confirm     string `json:"confirm" jsonschema:"the word docker, ask the user to type it"`
	Fingerprint string `json:"fingerprint" jsonschema:"fingerprint returned by get_runtime_update"`
}

type runtimeUpdateStarted struct {
	Started bool `json:"started"`
}

func registerRuntimeUpdateTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 7ccb2285c733
	addTool(server, &mcp.Tool{
		Name:        "get_runtime_update",
		Description: "Preview of a Docker Engine update on a server: packages and preflight checks. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskHealthInput) (*mcp.CallToolResult, apiclient.RuntimeUpdate, error) {
		r, err := client.GetRuntimeUpdate(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.RuntimeUpdate{}, fmt.Errorf("get runtime update: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "start_runtime_update",
		Description: "Backs up databases then updates Docker Engine, which may restart containers. Show the preview and get the user's typed confirmation first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in runtimeUpdateInput) (*mcp.CallToolResult, runtimeUpdateStarted, error) {
		if err := client.StartRuntimeUpdate(ctx, in.NodeID, in.Confirm, in.Fingerprint); err != nil {
			return nil, runtimeUpdateStarted{}, fmt.Errorf("start runtime update: %w", err)
		}
		return nil, runtimeUpdateStarted{Started: true}, nil
	})
}
