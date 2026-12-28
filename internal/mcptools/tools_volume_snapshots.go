package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type volumeSnapshotInput struct {
	Volume string `json:"volume" jsonschema:"docker volume name"`
}

type volumeRollbackInput struct {
	Volume   string   `json:"volume" jsonschema:"docker volume name"`
	Snapshot string   `json:"snapshot" jsonschema:"snapshot name"`
	Confirm  string   `json:"confirm,omitempty" jsonschema:"the volume name typed by the user, needed to roll back"`
	Destroys []string `json:"destroys,omitempty" jsonschema:"newer snapshots the preview listed, repeated to accept losing them"`
}

func registerVolumeSnapshotTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 836f0151aab6
	addTool(server, &mcp.Tool{
		Name:        "list_volume_snapshots",
		Description: "Instant snapshots of a volume on ZFS or Btrfs. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in volumeSnapshotInput) (*mcp.CallToolResult, apiclient.VolumeSnapshots, error) {
		r, err := client.ListVolumeSnapshots(ctx, in.Volume)
		if err != nil {
			return nil, apiclient.VolumeSnapshots{}, fmt.Errorf("list volume snapshots: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "create_volume_snapshot",
		Description: "Takes an instant snapshot of a volume.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in volumeSnapshotInput) (*mcp.CallToolResult, apiclient.VolumeSnapshot, error) {
		r, err := client.CreateVolumeSnapshot(ctx, in.Volume)
		if err != nil {
			return nil, apiclient.VolumeSnapshot{}, fmt.Errorf("create volume snapshot: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "rollback_volume_snapshot",
		Description: "Without confirm, previews a rollback. With the volume name typed by the user as confirm and the previewed destroys, puts the volume back.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in volumeRollbackInput) (*mcp.CallToolResult, apiclient.VolumeRollbackPreview, error) {
		r, err := client.PreviewVolumeRollback(ctx, in.Volume, in.Snapshot)
		if err == nil && in.Confirm != "" {
			err = client.RollbackVolume(ctx, in.Volume, in.Snapshot, in.Confirm, in.Destroys)
		}
		if err != nil {
			return nil, apiclient.VolumeRollbackPreview{}, fmt.Errorf("rollback volume snapshot: %w", err)
		}
		return nil, r, nil
	})
}
