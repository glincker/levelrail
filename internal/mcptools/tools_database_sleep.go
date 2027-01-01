package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getDatabaseSleepInput struct {
	Name string `json:"name"`
}

type setDatabaseSleepInput struct {
	Name   string `json:"name"`
	Action string `json:"action" jsonschema:"now (sleep) or wake"`
}

func registerDatabaseSleepTools(server *mcp.Server, client *apiclient.Client) {
	// ref: dd442e469e6d
	addTool(server, &mcp.Tool{
		Name:        "get_database_sleep",
		Description: "Database sleep state and blockers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getDatabaseSleepInput) (*mcp.CallToolResult, any, error) {
		out, err := client.GetDatabaseSleep(ctx, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("get sleep state for database %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "set_database_sleep",
		Description: "Stop (data kept) or wake a database.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setDatabaseSleepInput) (*mcp.CallToolResult, any, error) {
		var call func(context.Context, string) (apiclient.DatabaseSleepResource, error)
		switch in.Action {
		case "now":
			call = client.SleepDatabase
		case "wake":
			call = client.WakeDatabase
		default:
			return nil, nil, fmt.Errorf("unknown action %q: use now or wake", in.Action)
		}
		out, err := call(ctx, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("sleep %s for database %q: %w", in.Action, in.Name, err)
		}
		return nil, out, nil
	})
}
