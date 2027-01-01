package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type searchAllLogsInput struct {
	Text  string   `json:"text,omitempty" jsonschema:"only lines matching this search phrase"`
	Level string   `json:"level,omitempty" jsonschema:"minimum level: trace to fatal"`
	Apps  []string `json:"apps,omitempty" jsonschema:"limit to these apps; default all"`
	Since string   `json:"since,omitempty" jsonschema:"window start: 30m or RFC3339; default 1h"`
	Until string   `json:"until,omitempty" jsonschema:"window end: duration ago or RFC3339; default now"`
	Limit int      `json:"limit,omitempty" jsonschema:"newest matches across apps to return, default 100"`
}

func registerSearchAllLogsTool(server *mcp.Server, client *apiclient.Client) {
	// ref: b0698e9cb118
	addTool(server, &mcp.Tool{
		Name:        "search_all_logs",
		Description: "Search all readable apps' logs by text, level and window. For one app use query_logs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchAllLogsInput) (*mcp.CallToolResult, apiclient.AllLogSearchResource, error) {
		now := time.Now()
		from, to := now.Add(-apiclient.DefaultLogWindow), now
		var err error
		if in.Since != "" {
			if from, err = apiclient.ParseLogTime(in.Since, now); err != nil {
				return nil, apiclient.AllLogSearchResource{}, fmt.Errorf("since: %w", err)
			}
		}
		if in.Until != "" {
			if to, err = apiclient.ParseLogTime(in.Until, now); err != nil {
				return nil, apiclient.AllLogSearchResource{}, fmt.Errorf("until: %w", err)
			}
		}
		limit := in.Limit
		if limit <= 0 {
			limit = apiclient.DefaultLogMaxLines
		}
		res, err := client.SearchAllLogs(ctx, apiclient.AllLogSearch{Text: in.Text, Level: in.Level, Apps: in.Apps, From: from, To: to, Limit: limit})
		if err != nil {
			return nil, apiclient.AllLogSearchResource{}, fmt.Errorf("search all logs: %w", err)
		}
		return nil, res, nil
	})
}
