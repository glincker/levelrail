package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type backupForecastInput struct {
	TargetID string `json:"target_id" jsonschema:"backup target id"`
	Keep     int    `json:"keep,omitempty" jsonschema:"preview keeping the newest N per resource"`
}

func registerBackupForecastTools(server *mcp.Server, client *apiclient.Client) {
	// ref: c87369c569b9
	addTool(server, &mcp.Tool{
		Name:        "forecast_backup_storage",
		Description: "Backup target size, growth and estimated monthly price.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in backupForecastInput) (*mcp.CallToolResult, apiclient.BackupForecast, error) {
		out, err := client.ForecastBackupTarget(ctx, in.TargetID, in.Keep, 0)
		if err != nil {
			return nil, apiclient.BackupForecast{}, fmt.Errorf("forecast backup target %q: %w", in.TargetID, err)
		}
		return nil, out, nil
	})
}
