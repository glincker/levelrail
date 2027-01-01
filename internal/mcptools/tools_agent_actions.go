package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type recentlyDeletedItem struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	DeletedAt string `json:"deleted_at"`
	ExpiresAt string `json:"expires_at"`
}

type restoreDeletedInput struct {
	Kind string `json:"kind" jsonschema:"kind from list_recently_deleted"`
	Name string `json:"name"`
}

type volumeScheduleInput struct {
	Name     string `json:"name" jsonschema:"app name"`
	Volume   string `json:"volume" jsonschema:"volume name"`
	Schedule string `json:"schedule" jsonschema:"cron"`
	TargetID string `json:"target_id,omitempty" jsonschema:"optional when only one exists"`
}

func registerAgentActionTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 618a651d1155
	addTool(server, &mcp.Tool{
		Name:        "list_recently_deleted",
		Description: "List deleted resources that can still be restored.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []recentlyDeletedItem, error) {
		items, err := client.ListRecentlyDeleted(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list recently deleted: %w", err)
		}
		out := make([]recentlyDeletedItem, 0, len(items))
		for _, d := range items {
			out = append(out, recentlyDeletedItem{Kind: d.Kind, Name: d.Name, DeletedAt: d.DeletedAt.Format(time.RFC3339), ExpiresAt: d.ExpiresAt.Format(time.RFC3339)})
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "restore_recently_deleted",
		Description: "Restore a recently deleted resource. An approval_id means it waits for approval.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in restoreDeletedInput) (*mcp.CallToolResult, apiclient.RestoreResult, error) {
		out, err := client.RestoreRecentlyDeletedResult(ctx, in.Kind, in.Name)
		if err != nil {
			return nil, apiclient.RestoreResult{}, fmt.Errorf("restore %s %q: %w", in.Kind, in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_volume_backup_schedule",
		Description: "Schedule an app volume's backups.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in volumeScheduleInput) (*mcp.CallToolResult, backupScheduleOutput, error) {
		// Retention and the SQLite path are carried over, so changing the time never drops them.
		cur, err := client.GetVolumeBackupSchedule(ctx, in.Name, in.Volume)
		if err != nil {
			return nil, backupScheduleOutput{}, fmt.Errorf("read backup schedule of volume %q of app %q: %w", in.Volume, in.Name, err)
		}
		target := in.TargetID
		if target == "" {
			target = cur.TargetID
		}
		if target == "" {
			if target, err = onlyBackupTarget(ctx, client); err != nil {
				return nil, backupScheduleOutput{}, err
			}
		}
		set, err := client.SetVolumeBackupSchedule(ctx, in.Name, in.Volume, apiclient.SetVolumeBackupScheduleRequest{
			TargetID: target, Schedule: in.Schedule, Retain: cur.Retain, RetainDays: cur.RetainDays, SqlitePath: cur.SqlitePath,
			// A scheduled volume that keeps everything must stay that way.
			KeepRetention: cur.Schedule != "",
		})
		if err != nil {
			return nil, backupScheduleOutput{}, fmt.Errorf("schedule backups of volume %q of app %q: %w", in.Volume, in.Name, err)
		}
		return nil, backupScheduleOutput{Schedule: set.Schedule, TargetID: set.TargetID, Paused: set.Paused}, nil
	})
}
