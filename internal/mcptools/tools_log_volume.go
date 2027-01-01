package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type logVolumeInput struct {
	Text  string   `json:"text,omitempty" jsonschema:"only lines matching this search phrase"`
	Level string   `json:"level,omitempty" jsonschema:"minimum level: trace to fatal"`
	Apps  []string `json:"apps,omitempty" jsonschema:"limit to these apps; default all"`
	Since string   `json:"since,omitempty" jsonschema:"window start: 30m or RFC3339; default 1h"`
	Until string   `json:"until,omitempty" jsonschema:"window end: duration ago or RFC3339; default now"`
}

func registerLogVolumeTool(server *mcp.Server, client *apiclient.Client) {
	// ref: 648873ca4fa2
	addTool(server, &mcp.Tool{
		Name:        "log_volume",
		Description: "Matching log line counts per time bucket and level, to find when a spike started.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in logVolumeInput) (*mcp.CallToolResult, any, error) {
		now := time.Now()
		from, to := now.Add(-apiclient.DefaultLogWindow), now
		var err error
		if in.Since != "" {
			if from, err = apiclient.ParseLogTime(in.Since, now); err != nil {
				return nil, nil, fmt.Errorf("since: %w", err)
			}
		}
		if in.Until != "" {
			if to, err = apiclient.ParseLogTime(in.Until, now); err != nil {
				return nil, nil, fmt.Errorf("until: %w", err)
			}
		}
		res, err := client.GetLogVolume(ctx, apiclient.AllLogSearch{Text: in.Text, Level: in.Level, Apps: in.Apps, From: from, To: to})
		if err != nil {
			return nil, nil, fmt.Errorf("log volume: %w", err)
		}
		return nil, res, nil
	})
}
