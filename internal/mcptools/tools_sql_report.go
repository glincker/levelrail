package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type sqlReportInput struct {
	Database   string `json:"database"`
	ScheduleID string `json:"schedule_id"`
}

type setSQLReportInput struct {
	Database    string `json:"database"`
	ScheduleID  string `json:"schedule_id"`
	ChannelID   string `json:"channel_id" jsonschema:"notification channel; empty stops sending"`
	When        string `json:"when,omitempty" jsonschema:"always, rows or match"`
	Format      string `json:"format,omitempty" jsonschema:"table or csv"`
	MatchColumn string `json:"match_column,omitempty"`
	MatchOp     string `json:"match_op,omitempty"`
	MatchValue  string `json:"match_value,omitempty"`
}

func registerSQLReportTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 6ab877764ee0
	addTool(server, &mcp.Tool{
		Name:        "get_sql_report",
		Description: "Where a scheduled query's result is sent, and how the last send went.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sqlReportInput) (*mcp.CallToolResult, apiclient.SQLReport, error) {
		out, err := client.GetSQLReport(ctx, in.Database, in.ScheduleID)
		if err != nil {
			return nil, apiclient.SQLReport{}, fmt.Errorf("get sql report of %q: %w", in.Database, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_sql_report",
		Description: "Send a read-only scheduled query's result to a notification channel. Data leaves the server.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setSQLReportInput) (*mcp.CallToolResult, apiclient.SQLReport, error) {
		if in.ChannelID == "" {
			if err := client.DeleteSQLReport(ctx, in.Database, in.ScheduleID); err != nil {
				return nil, apiclient.SQLReport{}, fmt.Errorf("stop sql report of %q: %w", in.Database, err)
			}
			return nil, apiclient.SQLReport{}, nil
		}
		if in.When == "" {
			in.When = "rows"
		}
		if in.Format == "" {
			in.Format = "table"
		}
		out, err := client.SetSQLReport(ctx, in.Database, in.ScheduleID, apiclient.SQLReport{
			ChannelID: in.ChannelID, When: in.When, Format: in.Format,
			MatchColumn: in.MatchColumn, MatchOp: in.MatchOp, MatchValue: in.MatchValue,
		})
		if err != nil {
			return nil, apiclient.SQLReport{}, fmt.Errorf("set sql report of %q: %w", in.Database, err)
		}
		return nil, out, nil
	})
}
