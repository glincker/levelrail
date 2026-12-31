package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type appQueuesInput struct {
	App      string `json:"app" jsonschema:"app name"`
	Database string `json:"database,omitempty" jsonschema:"one linked Redis family database; default is all"`
	Cursor   string `json:"cursor,omitempty" jsonschema:"next_cursor, with database"`
}

type appQueueFailuresInput struct {
	App      string `json:"app" jsonschema:"app name"`
	Database string `json:"database" jsonschema:"from list_app_queues"`
	Queue    string `json:"queue" jsonschema:"from list_app_queues"`
	Prefix   string `json:"prefix,omitempty" jsonschema:"from list_app_queues"`
}

func registerAppQueueTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_app_queues",
		Description: "Job queue depth per linked Redis family database of an app. A null count means unknown, not zero.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appQueuesInput) (*mcp.CallToolResult, apiclient.AppQueues, error) {
		out, err := client.AppQueues(ctx, in.App, in.Database, in.Cursor)
		if err != nil {
			return nil, apiclient.AppQueues{}, fmt.Errorf("list app queues: %w", err)
		}
		if out.Databases == nil {
			out.Databases = []apiclient.AppQueuesDatabase{}
		}
		for i := range out.Databases {
			if out.Databases[i].Queues == nil {
				out.Databases[i].Queues = []apiclient.AppQueue{}
			}
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_app_queue_failures",
		Description: "Newest failed jobs of an app queue: reason and attempts, no job data.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appQueueFailuresInput) (*mcp.CallToolResult, apiclient.AppQueueFailures, error) {
		out, err := client.AppQueueFailures(ctx, in.App, in.Database, in.Queue, in.Prefix)
		if err != nil {
			return nil, apiclient.AppQueueFailures{}, fmt.Errorf("list app queue failures: %w", err)
		}
		if out.Jobs == nil {
			out.Jobs = []apiclient.AppQueueFailure{}
		}
		return nil, out, nil
	})
}
