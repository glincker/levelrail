package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerPreviewIdleTools(server *mcp.Server, client *apiclient.Client) {
	// ref: de653bdc4309
	addTool(server, &mcp.Tool{
		Name:        "get_preview_idle_report",
		Description: "Which of an app's previews are asleep and the memory that saves.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.PreviewIdleReport, error) {
		out, err := client.GetPreviewIdleReport(ctx, in.Name)
		if err != nil {
			return nil, apiclient.PreviewIdleReport{}, fmt.Errorf("preview idle report for app %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
