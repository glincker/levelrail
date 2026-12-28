package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerVolumeBackupTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_app_volume_backups",
		Description: "List an app volume's backups, newest first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in volumeBackupsInput) (*mcp.CallToolResult, []apiclient.BackupHistoryResource, error) {
		history, err := client.ListVolumeBackups(ctx, in.Name, in.Volume, apiclient.ListBackupsOptions{
			Limit:  in.Limit,
			Before: in.Before,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("list volume backups for app %q volume %q: %w", in.Name, in.Volume, err)
		}
		return nil, history, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "create_volume_backup",
		Description: "Start an app volume backup. Poll list_app_volume_backups.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createVolumeBackupInput) (*mcp.CallToolResult, databaseBackupOutput, error) {
		target := in.TargetID
		if target == "" {
			var err error
			if target, err = onlyBackupTarget(ctx, client); err != nil {
				return nil, databaseBackupOutput{}, err
			}
		}
		started, err := client.TriggerVolumeBackup(ctx, in.Name, in.Volume, target)
		if err != nil {
			return nil, databaseBackupOutput{}, fmt.Errorf("back up volume %q of app %q: %w", in.Volume, in.Name, err)
		}
		return nil, slimDatabaseBackup(started), nil
	})

	addTool(server, &mcp.Tool{
		Name:        "verify_backup",
		Description: "Check a backup is intact. Poll list_backup_verifications.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in backupVerificationsInput) (*mcp.CallToolResult, verifyBackupOutput, error) {
		var v apiclient.BackupVerificationResource
		var err error
		if in.Volume != "" {
			v, err = client.VerifyVolumeBackup(ctx, in.Name, in.Volume, in.BackupID)
		} else {
			v, err = client.VerifyBackup(ctx, in.Name, in.BackupID)
		}
		if err != nil {
			return nil, verifyBackupOutput{}, fmt.Errorf("verify backup %q of %q: %w", in.BackupID, in.Name, err)
		}
		return nil, verifyBackupOutput{ID: v.ID, Status: v.Status}, nil
	})
}

type createVolumeBackupInput struct {
	Name     string `json:"name" jsonschema:"app name"`
	Volume   string `json:"volume" jsonschema:"volume name"`
	TargetID string `json:"target_id,omitempty" jsonschema:"optional when only one exists"`
}

type verifyBackupOutput struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type volumeBackupsInput struct {
	Name   string `json:"name" jsonschema:"the app's name"`
	Volume string `json:"volume" jsonschema:"the service volume's name"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max rows to return, default the server's own default"`
	Before string `json:"before,omitempty" jsonschema:"only return backups started before this RFC3339 timestamp, for paging backward"`
}
