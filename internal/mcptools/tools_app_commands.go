package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type appCommandsResult struct {
	Commands []apiclient.AppCommandResource `json:"commands"`
}

type runAppCommandInput struct {
	Name    string `json:"name" jsonschema:"the app's name"`
	Command string `json:"command" jsonschema:"the saved command's name from list_app_commands"`
	Confirm string `json:"confirm,omitempty" jsonschema:"repeat the command name when the command requires confirmation, after the user agrees"`
}

func registerAppCommandTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 5e6d21e0fcb3
	addTool(server, &mcp.Tool{
		Name:        "list_app_commands",
		Description: "Saved commands of an app and whether you may run them.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, appCommandsResult, error) {
		res, err := client.ListAppCommands(ctx, in.Name)
		if err != nil {
			return nil, appCommandsResult{}, fmt.Errorf("list commands for app %q: %w", in.Name, err)
		}
		return nil, appCommandsResult{Commands: res}, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "run_app_command",
		Description: "Run one saved command in the app's running container and return its output.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in runAppCommandInput) (*mcp.CallToolResult, apiclient.AppCommandRunResource, error) {
		res, err := client.RunAppCommand(ctx, in.Name, in.Command, in.Confirm)
		if err != nil {
			return nil, apiclient.AppCommandRunResource{}, fmt.Errorf("run command %q on app %q: %w", in.Command, in.Name, err)
		}
		return nil, res, nil
	})
}
