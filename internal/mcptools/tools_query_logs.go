package mcptools

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type queryLogsInput struct {
	App      string `json:"app" jsonschema:"app name"`
	DeployID string `json:"deploy_id,omitempty" jsonschema:"only this attempt's time window"`
	Level    string `json:"level,omitempty" jsonschema:"minimum level: trace to fatal"`
	Since    string `json:"since,omitempty" jsonschema:"window start: 30m or RFC3339; default 1h"`
	Until    string `json:"until,omitempty" jsonschema:"window end: duration ago or RFC3339; default now"`
	Text     string `json:"text,omitempty" jsonschema:"only lines containing this phrase"`
	MaxLines int    `json:"max_lines,omitempty" jsonschema:"newest lines, default 100, byte capped"`
}

func registerQueryLogsTool(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "query_logs",
		Description: "Search app logs by level, time, deploy, text; newest matches and counts. Prefer over get_app_logs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in queryLogsInput) (*mcp.CallToolResult, apiclient.LogExcerpt, error) {
		ex, err := client.QueryLogsCompact(ctx, apiclient.LogQuery{
			App: in.App, Deploy: in.DeployID, Level: in.Level, Since: in.Since, Until: in.Until, Text: in.Text, MaxLines: in.MaxLines,
		}, apiclient.LogMaxBytesFromEnv(os.LookupEnv), time.Now())
		if err != nil {
			return nil, apiclient.LogExcerpt{}, fmt.Errorf("query logs: %w", err)
		}
		return nil, ex, nil
	})
}
