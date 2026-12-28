package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type deviceSNMPInput struct {
	DeviceID string `json:"device_id" jsonschema:"network device id"`
}

func registerDeviceSNMPTools(server *mcp.Server, client *apiclient.Client) {
	// ref: b0bff8b6495a
	addTool(server, &mcp.Tool{
		Name:        "get_network_device_snmp",
		Description: "Uptime, interfaces, printer supplies and temperatures of a switch, router or printer over SNMP. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deviceSNMPInput) (*mcp.CallToolResult, apiclient.DeviceSNMPReport, error) {
		r, err := client.GetDeviceSNMP(ctx, in.DeviceID)
		if err != nil {
			return nil, apiclient.DeviceSNMPReport{}, fmt.Errorf("get network device snmp: %w", err)
		}
		return nil, r, nil
	})
}
