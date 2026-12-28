package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type diskPlanInput struct {
	NodeID string `json:"node_id" jsonschema:"server id"`
	Disk   string `json:"disk" jsonschema:"disk name such as sdb"`
}

type diskFormatInput struct {
	NodeID      string `json:"node_id" jsonschema:"server id"`
	Disk        string `json:"disk" jsonschema:"disk name such as sdb"`
	Confirm     string `json:"confirm" jsonschema:"the disk name again, ask the user to type it"`
	Fingerprint string `json:"fingerprint" jsonschema:"fingerprint returned by plan_new_disk"`
}

func registerDiskAddTools(server *mcp.Server, client *apiclient.Client) {
	// ref: e0adfaab120d
	addTool(server, &mcp.Tool{
		Name:        "list_server_disks",
		Description: "Disks of a server and which are empty and can be added. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskHealthInput) (*mcp.CallToolResult, apiclient.HostDisks, error) {
		r, err := client.ListNodeDisks(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.HostDisks{}, fmt.Errorf("list server disks: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "plan_new_disk",
		Description: "Preview of formatting and mounting one empty disk. Changes nothing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskPlanInput) (*mcp.CallToolResult, apiclient.DiskPlan, error) {
		r, err := client.PlanNodeDisk(ctx, in.NodeID, in.Disk)
		if err != nil {
			return nil, apiclient.DiskPlan{}, fmt.Errorf("plan new disk: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "format_new_disk",
		Description: "Erases and formats an empty disk and mounts it. Show the plan_new_disk result and get the user's typed confirmation first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskFormatInput) (*mcp.CallToolResult, apiclient.DiskPlan, error) {
		r, err := client.FormatNodeDisk(ctx, in.NodeID, in.Disk, in.Confirm, in.Fingerprint)
		if err != nil {
			return nil, apiclient.DiskPlan{}, fmt.Errorf("format new disk: %w", err)
		}
		return nil, r, nil
	})
}
