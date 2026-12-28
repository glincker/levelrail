package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type composeMovePlanInput struct {
	Name   string `json:"name" jsonschema:"compose app name"`
	NodeID string `json:"node_id" jsonschema:"target node id"`
}

type composeMoveStartInput struct {
	Name    string `json:"name" jsonschema:"compose app name"`
	NodeID  string `json:"node_id" jsonschema:"target node id"`
	Confirm bool   `json:"confirm" jsonschema:"must be true; plan_compose_move first"`
}

func registerComposeMoveTools(server *mcp.Server, client *apiclient.Client) {
	// ref: dd6c5c9b117a
	addTool(server, &mcp.Tool{
		Name:        "plan_compose_move",
		Description: "Dry run of moving a whole compose app to another node.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeMovePlanInput) (*mcp.CallToolResult, apiclient.ComposeMovePreview, error) {
		out, err := client.PreviewComposeMove(ctx, in.Name, in.NodeID)
		if err != nil {
			return nil, apiclient.ComposeMovePreview{}, fmt.Errorf("plan move of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "move_compose_stack",
		Description: "Stop, copy and restart a compose app on another node. Needs confirm=true.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeMoveStartInput) (*mcp.CallToolResult, apiclient.ComposeMove, error) {
		if !in.Confirm {
			return nil, apiclient.ComposeMove{}, errors.New("move_compose_stack needs confirm=true; run plan_compose_move first")
		}
		out, err := client.StartComposeMove(ctx, in.Name, in.NodeID)
		if err != nil {
			return nil, apiclient.ComposeMove{}, fmt.Errorf("move %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_compose_move",
		Description: "Progress of the latest move of a compose app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeAppInput) (*mcp.CallToolResult, apiclient.ComposeMove, error) {
		out, err := client.GetComposeMove(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ComposeMove{}, fmt.Errorf("get move of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
