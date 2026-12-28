package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type hostConfigInput struct {
	Capture bool `json:"capture,omitempty" jsonschema:"capture now before listing"`
}

type hostConfigOutput struct {
	Snapshots []apiclient.HostConfigSnapshot `json:"snapshots"`
}

// File contents and restore are deliberately not exposed to agents.
func registerHostConfigTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 07420c1b1d97
	addTool(server, &mcp.Tool{
		Name:        "server_config_snapshots",
		Description: "Snapshots of this server's configuration files; optionally capture one now.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in hostConfigInput) (*mcp.CallToolResult, hostConfigOutput, error) {
		var out hostConfigOutput
		if in.Capture {
			if _, err := client.CaptureHostConfig(ctx); err != nil {
				return nil, out, fmt.Errorf("capture server config: %w", err)
			}
		}
		snaps, err := client.ListHostConfigSnapshots(ctx)
		if err != nil {
			return nil, out, fmt.Errorf("list server config snapshots: %w", err)
		}
		out.Snapshots = snaps
		return nil, out, nil
	})
}
