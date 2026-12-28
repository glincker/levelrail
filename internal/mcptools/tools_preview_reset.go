package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type resetPreviewDataInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	PR      int    `json:"pr" jsonschema:"pull request number"`
	Confirm string `json:"confirm" jsonschema:"the preview app name, typed by the user"`
}

func registerPreviewResetTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 081056d305ec
	addTool(server, &mcp.Tool{
		Name:        "reset_preview_data",
		Description: "Delete a preview's own databases and redeploy so they are seeded again. Never touches production data.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in resetPreviewDataInput) (*mcp.CallToolResult, apiclient.PreviewEnvironmentResource, error) {
		out, err := client.ResetPreviewData(ctx, in.Name, in.PR, in.Confirm)
		if err != nil {
			return nil, apiclient.PreviewEnvironmentResource{}, fmt.Errorf("reset preview data for app %q pr %d: %w", in.Name, in.PR, err)
		}
		return nil, out, nil
	})
}
