package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type databaseInsightInput struct {
	Name string `json:"name" jsonschema:"database name"`
}

type databaseBackupDaysInput struct {
	Name     string `json:"name" jsonschema:"database name"`
	Days     int    `json:"days,omitempty" jsonschema:"days back"`
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA zone for day bounds"`
}

func registerDatabaseInsightTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_database_report",
		Description: "One database's size, growth, last backup, restore drill and slow queries. available=false means no data.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseInsightInput) (*mcp.CallToolResult, apiclient.DatabaseReport, error) {
		out, err := client.GetDatabaseReport(ctx, in.Name)
		if err != nil {
			return nil, apiclient.DatabaseReport{}, fmt.Errorf("get database report: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_database_backup_days",
		Description: "One database's backup runs per day by outcome, to spot gaps.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseBackupDaysInput) (*mcp.CallToolResult, apiclient.DatabaseBackupDays, error) {
		out, err := client.GetDatabaseBackupDays(ctx, in.Name, in.Days, in.Timezone)
		if err != nil {
			return nil, apiclient.DatabaseBackupDays{}, fmt.Errorf("get database backup days: %w", err)
		}
		if out.Days == nil {
			out.Days = []apiclient.DatabaseBackupDay{}
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_database_restore_estimate",
		Description: "Likely restore time for a database from past restores; known=false means no data.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseInsightInput) (*mcp.CallToolResult, apiclient.DatabaseRestoreEstimate, error) {
		out, err := client.GetDatabaseRestoreEstimate(ctx, in.Name)
		if err != nil {
			return nil, apiclient.DatabaseRestoreEstimate{}, fmt.Errorf("get database restore estimate: %w", err)
		}
		return nil, out, nil
	})
}
