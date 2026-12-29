package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type restartPluginInput struct {
	Name string `json:"name" jsonschema:"plugin name"`
}

type restartPluginOutput struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Health  string `json:"health"`
}

type replayDeliveryInput struct {
	DeliveryID string `json:"delivery_id" jsonschema:"event webhook delivery id"`
}

type replayDeliveryOutput struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

func registerResumeTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 6ae94e4c29da
	addTool(server, &mcp.Tool{
		Name:        "restart_plugin",
		Description: "Restart a plugin that is down. A healthy one is refused.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in restartPluginInput) (*mcp.CallToolResult, restartPluginOutput, error) {
		cur, err := client.GetPlugin(ctx, in.Name)
		if err != nil {
			return nil, restartPluginOutput{}, fmt.Errorf("read plugin %q: %w", in.Name, err)
		}
		if cur.Running && cur.Health == "healthy" {
			return nil, restartPluginOutput{}, fmt.Errorf("plugin %q is healthy, not restarting it", in.Name)
		}
		p, err := client.RestartPlugin(ctx, in.Name)
		if err != nil {
			return nil, restartPluginOutput{}, fmt.Errorf("restart plugin %q: %w", in.Name, err)
		}
		return nil, restartPluginOutput{Name: p.Name, Running: p.Running, Health: p.Health}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "replay_event_webhook_delivery",
		Description: "Send one event webhook delivery again.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in replayDeliveryInput) (*mcp.CallToolResult, replayDeliveryOutput, error) {
		d, err := client.ReplayEventWebhookDelivery(ctx, in.DeliveryID)
		if err != nil {
			return nil, replayDeliveryOutput{}, fmt.Errorf("replay delivery %q: %w", in.DeliveryID, err)
		}
		return nil, replayDeliveryOutput{ID: d.ID, State: d.State}, nil
	})
}
