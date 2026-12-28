package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type replayPreviewInput struct {
	Name string `json:"name" jsonschema:"app name"`
	PR   int    `json:"pr" jsonschema:"pull request number"`
}

func registerPreviewReplayTools(server *mcp.Server, client *apiclient.Client) {
	// ref: c35e918ea76f
	addTool(server, &mcp.Tool{
		Name:        "replay_requests_against_preview",
		Description: "Send captured GET requests to the live app and a preview, without visitor credentials; lists status, latency and JSON shape differences.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in replayPreviewInput) (*mcp.CallToolResult, apiclient.PreviewReplay, error) {
		out, err := client.ReplayAgainstPreview(ctx, in.Name, in.PR)
		if err != nil {
			return nil, apiclient.PreviewReplay{}, fmt.Errorf("replay against preview of app %q pr %d: %w", in.Name, in.PR, err)
		}
		return nil, out, nil
	})
}
