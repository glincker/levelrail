package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type scrubInput struct {
	NodeID string `json:"node_id" jsonschema:"server id"`
	Kind   string `json:"kind" jsonschema:"zfs or btrfs"`
	Name   string `json:"name" jsonschema:"pool name or mount path from list_storage_pools"`
}

func registerStoragePoolTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 46cf02b1e451
	addTool(server, &mcp.Tool{
		Name:        "list_storage_pools",
		Description: "ZFS pools and Btrfs filesystems of a server: state, error count, capacity and last scrub. Read-only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diskHealthInput) (*mcp.CallToolResult, apiclient.StoragePools, error) {
		r, err := client.ListStoragePools(ctx, in.NodeID)
		if err != nil {
			return nil, apiclient.StoragePools{}, fmt.Errorf("list storage pools: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "scrub_storage_pool",
		Description: "Starts a scrub that verifies the data of one pool on the control plane server.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in scrubInput) (*mcp.CallToolResult, diskSelfTestOutput, error) {
		if err := client.ScrubStoragePool(ctx, in.NodeID, in.Kind, in.Name); err != nil {
			return nil, diskSelfTestOutput{}, fmt.Errorf("scrub storage pool: %w", err)
		}
		return nil, diskSelfTestOutput{Started: true}, nil
	})
}
