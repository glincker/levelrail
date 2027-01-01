package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type deliveryFailuresInput struct {
	App     string `json:"app,omitempty" jsonschema:"one app; default is every app you can read"`
	Project string `json:"project,omitempty" jsonschema:"project id, when app is empty"`
	Window  string `json:"window,omitempty" jsonschema:"e.g. 24h or 7d"`
}

type quietAppsInput struct {
	Days int `json:"days,omitempty" jsonschema:"days without a deploy"`
}

type searchDeployLogsInput struct {
	App   string `json:"app" jsonschema:"app name"`
	Query string `json:"query" jsonschema:"2 to 200 characters, any case"`
}

func registerTriageTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_delivery_failures",
		Description: "Failed deploys over a window by failure code, with the apps hit.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deliveryFailuresInput) (*mcp.CallToolResult, apiclient.DeliveryFailures, error) {
		out, err := client.DeliveryFailures(ctx, in.App, in.Project, in.Window)
		if err != nil {
			return nil, apiclient.DeliveryFailures{}, fmt.Errorf("get delivery failures: %w", err)
		}
		if out.Reasons == nil {
			out.Reasons = []apiclient.DeliveryFailureReason{}
		}
		for i := range out.Reasons {
			if out.Reasons[i].Apps == nil {
				out.Reasons[i].Apps = []string{}
			}
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_quiet_apps",
		Description: "Apps with no recent deploy: quiet (no traffic) or unknown (unobservable).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in quietAppsInput) (*mcp.CallToolResult, apiclient.QuietApps, error) {
		out, err := client.QuietApps(ctx, in.Days)
		if err != nil {
			return nil, apiclient.QuietApps{}, fmt.Errorf("list quiet apps: %w", err)
		}
		if out.Apps == nil {
			out.Apps = []apiclient.QuietApp{}
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "search_deploy_logs",
		Description: "Find text in the masked logs of an app's newest deploys. truncated means a match or time cap cut it short.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchDeployLogsInput) (*mcp.CallToolResult, apiclient.DeployLogSearch, error) {
		out, err := client.SearchDeployLogs(ctx, in.App, in.Query)
		if err != nil {
			return nil, apiclient.DeployLogSearch{}, fmt.Errorf("search deploy logs: %w", err)
		}
		if out.Matches == nil {
			out.Matches = []apiclient.DeployLogMatch{}
		}
		return nil, out, nil
	})
}
