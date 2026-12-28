package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getMigrationRehearsalInput struct {
	Name string `json:"name" jsonschema:"app name"`
	ID   string `json:"id,omitempty" jsonschema:"rehearsal id; empty lists the app's runs"`
}

type getMigrationRehearsalOutput struct {
	Rehearsal *apiclient.MigrationRehearsal     `json:"rehearsal,omitempty"`
	List      *apiclient.MigrationRehearsalList `json:"list,omitempty"`
}

type rehearseMigrationInput struct {
	Name     string `json:"name" jsonschema:"app name"`
	Database string `json:"database,omitempty" jsonschema:"optional when the app has one"`
}

type rehearseMigrationOutput struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// maskText hides registered and secret-shaped values: a command or its output can echo credentials.
func maskText(s string) string { return secretmask.RedactText(secretmask.Mask(s)) }

func maskRehearsal(m apiclient.MigrationRehearsal) apiclient.MigrationRehearsal {
	// ref: 42c1e491a7c4
	m.Command, m.Output, m.Reason = maskText(m.Command), maskText(m.Output), maskText(m.Reason)
	if m.SchemaDiff != nil {
		diff := *m.SchemaDiff
		diff.SQL = maskText(diff.SQL)
		m.SchemaDiff = &diff
	}
	return m
}

func registerMigrationRehearsalTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_migration_rehearsal",
		Description: "Read migration rehearsals run against a database copy: status, exit code, output, schema changes. Starts nothing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getMigrationRehearsalInput) (*mcp.CallToolResult, getMigrationRehearsalOutput, error) {
		if in.ID != "" {
			m, err := client.GetMigrationRehearsal(ctx, in.Name, in.ID)
			if err != nil {
				return nil, getMigrationRehearsalOutput{}, fmt.Errorf("get migration rehearsal %q of app %q: %w", in.ID, in.Name, err)
			}
			m = maskRehearsal(m)
			return nil, getMigrationRehearsalOutput{Rehearsal: &m}, nil
		}
		list, err := client.ListMigrationRehearsals(ctx, in.Name)
		if err != nil {
			return nil, getMigrationRehearsalOutput{}, fmt.Errorf("list migration rehearsals of app %q: %w", in.Name, err)
		}
		list.Command = maskText(list.Command)
		for i := range list.Rehearsals {
			list.Rehearsals[i] = maskRehearsal(list.Rehearsals[i])
		}
		return nil, getMigrationRehearsalOutput{List: &list}, nil
	})

	// No command field: only the app's saved migration command can run.
	addTool(server, &mcp.Tool{
		Name:        "rehearse_migration",
		Description: "Run the app's saved migration on a database copy. Poll get_migration_rehearsal.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in rehearseMigrationInput) (*mcp.CallToolResult, rehearseMigrationOutput, error) {
		m, err := client.StartMigrationRehearsal(ctx, in.Name, apiclient.MigrationRehearsalRequest{Database: in.Database})
		if err != nil {
			return nil, rehearseMigrationOutput{}, fmt.Errorf("rehearse migration of app %q: %w", in.Name, err)
		}
		return nil, rehearseMigrationOutput{ID: m.ID, Status: m.Status}, nil
	})
}
