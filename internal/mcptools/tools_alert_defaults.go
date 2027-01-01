package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type setDefaultAlertInput struct {
	ID      string `json:"id" jsonschema:"id from list_default_alerts"`
	Enabled bool   `json:"enabled"`
}

func registerAlertDefaultTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 097dd92b72ee
	addTool(server, &mcp.Tool{
		Name:        "list_default_alerts",
		Description: "Built-in alerts covering every app and server, with enabled and firing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.DefaultAlert, error) {
		out, err := client.ListDefaultAlerts(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list default alerts: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_default_alert",
		Description: "Turn one built-in alert on or off.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setDefaultAlertInput) (*mcp.CallToolResult, apiclient.DefaultAlert, error) {
		out, err := client.SetDefaultAlertEnabled(ctx, in.ID, in.Enabled)
		if err != nil {
			return nil, apiclient.DefaultAlert{}, fmt.Errorf("set default alert %q: %w", in.ID, err)
		}
		return nil, out, nil
	})
}
