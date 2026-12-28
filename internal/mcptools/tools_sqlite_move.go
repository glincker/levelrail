package mcptools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type sqliteMovePlanInput struct {
	App    string `json:"app"`
	Volume string `json:"volume,omitempty"`
	Path   string `json:"path,omitempty" jsonschema:"file inside the volume; empty lists files"`
}

type sqliteMovePlanOutput struct {
	State apiclient.SqliteMove `json:"state"`
	Files []string             `json:"files,omitempty"`
	Plan  json.RawMessage      `json:"plan,omitempty"`
}

type sqliteMoveRunInput struct {
	App      string `json:"app"`
	Action   string `json:"action" jsonschema:"rehearse, switch or undo"`
	Volume   string `json:"volume,omitempty"`
	Path     string `json:"path,omitempty"`
	Database string `json:"database,omitempty" jsonschema:"empty managed postgres database"`
	EnvVar   string `json:"env_var,omitempty"`
	Confirm  string `json:"confirm,omitempty" jsonschema:"app name, required for switch and undo"`
}

func registerSqliteMoveTools(server *mcp.Server, client *apiclient.Client) {
	// ref: fae5b1ab6dd5
	addTool(server, &mcp.Tool{
		Name:        "preview_sqlite_move",
		Description: "State of an app's SQLite to Postgres move, the volume's database files, or the plan for one file.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sqliteMovePlanInput) (*mcp.CallToolResult, sqliteMovePlanOutput, error) {
		var out sqliteMovePlanOutput
		var err error
		if out.State, err = client.GetSqliteMove(ctx, in.App); err != nil {
			return nil, out, fmt.Errorf("get sqlite move of %q: %w", in.App, err)
		}
		switch {
		case in.Volume == "":
		case in.Path == "":
			if out.Files, err = client.ListSqliteFiles(ctx, in.App, in.Volume); err != nil {
				return nil, out, fmt.Errorf("list sqlite files of %q: %w", in.App, err)
			}
		default:
			if out.Plan, err = client.PlanSqliteMove(ctx, in.App, apiclient.SqliteMoveRequest{Volume: in.Volume, Path: in.Path}); err != nil {
				return nil, out, fmt.Errorf("plan sqlite move of %q: %w", in.App, err)
			}
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "run_sqlite_move",
		Description: "Rehearse, switch or undo a SQLite to Postgres move. Writes during a switch are lost. Poll preview_sqlite_move.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sqliteMoveRunInput) (*mcp.CallToolResult, apiclient.SqliteMove, error) {
		if in.Action != "rehearse" && in.Action != "switch" && in.Action != "undo" {
			return nil, apiclient.SqliteMove{}, fmt.Errorf("action must be rehearse, switch or undo")
		}
		out, err := client.RunSqliteMove(ctx, in.App, in.Action, apiclient.SqliteMoveRequest{
			Volume: in.Volume, Path: in.Path, Database: in.Database, EnvVar: in.EnvVar, Confirm: in.Confirm,
		})
		if err != nil {
			return nil, apiclient.SqliteMove{}, fmt.Errorf("%s sqlite move of %q: %w", in.Action, in.App, err)
		}
		return nil, out, nil
	})
}
