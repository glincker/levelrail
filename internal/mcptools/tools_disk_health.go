package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type diskHealthInput struct {
	NodeID string `json:"node_id" jsonschema:"server id"`
}

type diskSelfTestInput struct {
	NodeID string `json:"node_id" jsonschema:"server id"`
	Disk   string `json:"disk" jsonschema:"disk name such as sda or nvme0n1"`
	Kind   string `json:"kind" jsonschema:"short or long"`
}

type diskSelfTestOutput struct {
	Started bool `json:"started"`
}

func registerDiskHealthTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_node_disk_health",
		Description: "Stored SMART history of a server's disks: reallocated, pending and media errors, wear and which counters grew. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskHealthInput) (*mcp.CallToolResult, apiclient.DiskHealth, error) {
		r, err := client.GetNodeDiskHealth(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.DiskHealth{}, fmt.Errorf("get node disk health: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "start_disk_self_test",
		Description: "Starts a short or long SMART self-test on a disk of the control plane server. Data is left alone.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskSelfTestInput) (*mcp.CallToolResult, diskSelfTestOutput, error) {
		if err := client.StartDiskSelfTest(ctx, in.NodeID, in.Disk, in.Kind); err != nil {
			return nil, diskSelfTestOutput{}, fmt.Errorf("start disk self test: %w", err)
		}
		return nil, diskSelfTestOutput{Started: true}, nil
	})
}
