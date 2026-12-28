package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type hostIOInput struct {
	NodeID string `json:"node_id" jsonschema:"server id"`
}

type nodeHardwareInput struct {
	NodeID  string `json:"node_id,omitempty" jsonschema:"server id; empty for the control plane with section kernel"`
	Section string `json:"section" jsonschema:"disk_health, gpu, host_io, kernel or transfer"`
}

type nodeHardwareOutput struct {
	Section string `json:"section"`
	Data    any    `json:"data"`
}

func nodeHardware(ctx context.Context, c *apiclient.Client, in nodeHardwareInput) (any, error) {
	// ref: 23f970da0bc5
	if in.NodeID == "" && in.Section != "kernel" {
		return nil, errors.New("node_id is required")
	}
	switch in.Section {
	case "disk_health":
		return c.GetNodeDiskHealth(ctx, in.NodeID)
	case "gpu":
		return c.GetNodeGPUMetrics(ctx, in.NodeID)
	case "host_io":
		return c.GetNodeHostIO(ctx, in.NodeID)
	case "kernel":
		return c.GetKernelEvents(ctx, in.NodeID)
	case "transfer":
		return c.GetNodeTransfer(ctx, in.NodeID)
	}
	return nil, fmt.Errorf("unknown section %q", in.Section)
}

func registerNodeHardwareTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_node_hardware",
		Description: "A server's disk SMART history, GPU metrics, disk and link IO, kernel log events (OOM, disk errors) or network transfer, by section. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeHardwareInput) (*mcp.CallToolResult, nodeHardwareOutput, error) {
		data, err := nodeHardware(ctx, client, in)
		if err != nil {
			return nil, nodeHardwareOutput{}, fmt.Errorf("get node hardware %s: %w", in.Section, err)
		}
		return nil, nodeHardwareOutput{Section: in.Section, Data: data}, nil
	})
}
