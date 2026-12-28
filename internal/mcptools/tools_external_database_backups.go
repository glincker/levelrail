package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type externalBackupsInput struct {
	Name string `json:"name" jsonschema:"external database name"`
}

type createExternalBackupInput struct {
	Name          string `json:"name" jsonschema:"external database name"`
	TargetID      string `json:"target_id,omitempty" jsonschema:"default: the scheduled or only target"`
	RestoreTestID string `json:"restore_test_id,omitempty" jsonschema:"backup id to restore into a throwaway server instead of backing up"`
}

func registerExternalDatabaseBackupTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 223b16c01a14
	addTool(server, &mcp.Tool{
		Name:        "list_external_database_backups",
		Description: "Schedule and backups of an external database, newest first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in externalBackupsInput) (*mcp.CallToolResult, apiclient.ExternalBackups, error) {
		out, err := client.ListExternalDatabaseBackups(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ExternalBackups{}, fmt.Errorf("list backups of external database %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "create_external_database_backup",
		Description: "Back up an external database, or restore-test one backup. Poll list_external_database_backups.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createExternalBackupInput) (*mcp.CallToolResult, apiclient.ExternalBackupRun, error) {
		if in.RestoreTestID != "" {
			out, err := client.TestExternalDatabaseBackup(ctx, in.Name, in.RestoreTestID)
			if err != nil {
				return nil, apiclient.ExternalBackupRun{}, fmt.Errorf("restore test external database %q: %w", in.Name, err)
			}
			return nil, out, nil
		}
		target := in.TargetID
		if target == "" {
			list, err := client.ListExternalDatabaseBackups(ctx, in.Name)
			if err != nil {
				return nil, apiclient.ExternalBackupRun{}, fmt.Errorf("list backups of external database %q: %w", in.Name, err)
			}
			if list.Schedule == nil {
				if target, err = onlyBackupTarget(ctx, client); err != nil {
					return nil, apiclient.ExternalBackupRun{}, err
				}
			}
		}
		out, err := client.TriggerExternalDatabaseBackup(ctx, in.Name, target)
		if err != nil {
			return nil, apiclient.ExternalBackupRun{}, fmt.Errorf("back up external database %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
