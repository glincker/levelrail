package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerMQTTTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "mqtt_status",
		Description: "What is published over MQTT for Home Assistant, the last publish and its error. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.MQTTStatus, error) {
		r, err := client.GetMQTT(ctx)
		if err != nil {
			return nil, apiclient.MQTTStatus{}, fmt.Errorf("get mqtt status: %w", err)
		}
		return nil, r, nil
	})
}
