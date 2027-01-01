package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type outageInput struct {
	ID string `json:"id,omitempty" jsonschema:"outage id; empty reports the latest"`
}

func registerOutageTools(server *mcp.Server, client *apiclient.Client) {
	// ref: bcbb3796df5b
	addTool(server, &mcp.Tool{
		Name:        "get_outage_report",
		Description: "After a reboot, restart or uplink loss: apps not back and jobs and backups missed. Read-only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in outageInput) (*mcp.CallToolResult, apiclient.OutageRecap, error) {
		if in.ID == "" {
			list, err := client.ListOutages(ctx)
			if err != nil {
				return nil, apiclient.OutageRecap{}, fmt.Errorf("list outages: %w", err)
			}
			if len(list.Outages) == 0 {
				return nil, apiclient.OutageRecap{}, nil
			}
			in.ID = list.Outages[0].ID
		}
		r, err := client.GetOutageRecap(ctx, in.ID)
		if err != nil {
			return nil, apiclient.OutageRecap{}, fmt.Errorf("get outage report: %w", err)
		}
		return nil, r, nil
	})
}
