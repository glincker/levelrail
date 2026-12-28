package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type deployCalendarInput struct {
	From string `json:"from,omitempty" jsonschema:"range start, RFC3339"`
	To   string `json:"to,omitempty" jsonschema:"range end, RFC3339"`
}

func registerDeployCalendarTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 152dfe372919
	addTool(server, &mcp.Tool{
		Name:        "get_deploy_calendar",
		Description: "Releases, scheduled deploys and freeze windows in a date range.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployCalendarInput) (*mcp.CallToolResult, apiclient.DeployCalendar, error) {
		cal, err := client.GetDeployCalendar(ctx, in.From, in.To)
		if err != nil {
			return nil, apiclient.DeployCalendar{}, fmt.Errorf("deploy calendar: %w", err)
		}
		return nil, cal, nil
	})
}
