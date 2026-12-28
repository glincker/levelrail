package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type deviceConfigsInput struct {
	RunID string `json:"run_id,omitempty" jsonschema:"export this source now before listing"`
}

type deviceConfigsOutput struct {
	Changed *bool                          `json:"changed,omitempty"`
	Sources []apiclient.DeviceConfigSource `json:"sources"`
}

// Exported content is never returned: it holds device passwords.
func registerDeviceConfigTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 4b4c3b779116
	addTool(server, &mcp.Tool{
		Name:        "device_config_backups",
		Description: "Router and switch config backups with last run and change state; optionally export one now.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deviceConfigsInput) (*mcp.CallToolResult, deviceConfigsOutput, error) {
		var out deviceConfigsOutput
		if in.RunID != "" {
			changed, err := client.RunDeviceConfig(ctx, in.RunID)
			if err != nil {
				return nil, out, fmt.Errorf("export device config %q: %w", in.RunID, err)
			}
			out.Changed = &changed
		}
		sources, err := client.ListDeviceConfigs(ctx)
		if err != nil {
			return nil, out, fmt.Errorf("list device config backups: %w", err)
		}
		out.Sources = sources
		return nil, out, nil
	})
}
