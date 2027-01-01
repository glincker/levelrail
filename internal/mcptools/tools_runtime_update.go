package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type runtimeUpdateInput struct {
	NodeID      string `json:"node_id" jsonschema:"server id"`
	Confirm     string `json:"confirm" jsonschema:"the word docker, typed by the user"`
	Fingerprint string `json:"fingerprint" jsonschema:"fingerprint returned by get_runtime_update"`
}

type runtimeUpdateStarted struct {
	Started bool `json:"started"`
}

func registerRuntimeUpdateTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 7ccb2285c733
	addTool(server, &mcp.Tool{
		Name:        "get_runtime_update",
		Description: "Preview a server's Docker Engine update: packages and preflight.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskHealthInput) (*mcp.CallToolResult, apiclient.RuntimeUpdate, error) {
		r, err := client.GetRuntimeUpdate(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.RuntimeUpdate{}, fmt.Errorf("get runtime update: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "start_runtime_update",
		Description: "Back up databases, then update Docker Engine (may restart containers). Needs typed confirmation.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in runtimeUpdateInput) (*mcp.CallToolResult, runtimeUpdateStarted, error) {
		if err := client.StartRuntimeUpdate(ctx, in.NodeID, in.Confirm, in.Fingerprint); err != nil {
			return nil, runtimeUpdateStarted{}, fmt.Errorf("start runtime update: %w", err)
		}
		return nil, runtimeUpdateStarted{Started: true}, nil
	})
}
