package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type composeAppInput struct {
	Name string `json:"name" jsonschema:"compose app name"`
}

type applyComposeUpdatesInput struct {
	Name     string   `json:"name" jsonschema:"compose app name"`
	Services []string `json:"services" jsonschema:"service keys to update"`
	Revision int      `json:"revision,omitempty" jsonschema:"from list_compose_updates"`
	Confirm  bool     `json:"confirm" jsonschema:"must be true; list_compose_updates first"`
}

func registerComposeUpdateTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 24c9d8025593
	addTool(server, &mcp.Tool{
		Name:        "list_compose_updates",
		Description: "Newer images per service of a compose app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeAppInput) (*mcp.CallToolResult, apiclient.ComposeUpdates, error) {
		out, err := client.ComposeUpdatesFor(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ComposeUpdates{}, fmt.Errorf("list compose updates for %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "apply_compose_updates",
		Description: "Deploy newer images for chosen services as a new revision. Needs confirm=true.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in applyComposeUpdatesInput) (*mcp.CallToolResult, apiclient.ComposeUpdatesApplied, error) {
		if !in.Confirm {
			return nil, apiclient.ComposeUpdatesApplied{}, errors.New("apply_compose_updates needs confirm=true; run list_compose_updates first")
		}
		out, err := client.ApplyComposeUpdates(ctx, in.Name, in.Services, in.Revision)
		if err != nil {
			return nil, apiclient.ComposeUpdatesApplied{}, fmt.Errorf("apply compose updates for %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
