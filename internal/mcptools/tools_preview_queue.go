package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type previewQueueOutput struct {
	Queue []apiclient.PreviewQueueEntry `json:"queue"`
}

func registerPreviewQueueTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 4b66fd672ed5
	addTool(server, &mcp.Tool{
		Name:        "get_preview_queue",
		Description: "Pull requests waiting for a preview slot of an app, in start order.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, previewQueueOutput, error) {
		q, err := client.ListPreviewQueue(ctx, in.Name)
		if err != nil {
			return nil, previewQueueOutput{}, fmt.Errorf("preview queue for app %q: %w", in.Name, err)
		}
		return nil, previewQueueOutput{Queue: q}, nil
	})
}
