package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerBackupVerificationTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_backup_verifications",
		Description: "A database backup's verification attempts, newest first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in backupVerificationsInput) (*mcp.CallToolResult, []apiclient.BackupVerificationResource, error) {
		verifications, err := listVerifications(ctx, client, in)
		if err != nil {
			return nil, nil, fmt.Errorf("list verifications for backup %q of database %q: %w", in.BackupID, in.Name, err)
		}
		return nil, verifications, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_latest_backup_verification",
		Description: "A database backup's newest verification, empty if none ran.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in backupVerificationsInput) (*mcp.CallToolResult, apiclient.BackupVerificationResource, error) {
		verifications, err := listVerifications(ctx, client, in)
		if err != nil {
			return nil, apiclient.BackupVerificationResource{}, fmt.Errorf("get latest verification for backup %q of database %q: %w", in.BackupID, in.Name, err)
		}
		if len(verifications) == 0 {
			return nil, apiclient.BackupVerificationResource{}, nil
		}
		return nil, verifications[0], nil
	})
}

// listVerifications reads a volume backup's attempts when volume is set, else a database backup's.
func listVerifications(ctx context.Context, client *apiclient.Client, in backupVerificationsInput) ([]apiclient.BackupVerificationResource, error) {
	if in.Volume != "" {
		return client.ListVolumeBackupVerifications(ctx, in.Name, in.Volume, in.BackupID)
	}
	return client.ListBackupVerifications(ctx, in.Name, in.BackupID)
}

type databasePITRInput struct {
	Name string `json:"name" jsonschema:"database name"`
}

// databasePITROutput is a slim view of the status so the tool stays cheap to list.
type databasePITROutput struct {
	Enabled     bool   `json:"enabled"`
	RestoreMode string `json:"restore_mode,omitempty"`
	WindowStart string `json:"window_start,omitempty"`
	WindowEnd   string `json:"window_end,omitempty"`
	WindowError string `json:"window_error,omitempty"`
}

func registerDatabasePITRTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_database_pitr_status",
		Description: "A database's point-in-time restore state: enabled, recoverable window, in-place or new-database restore.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databasePITRInput) (*mcp.CallToolResult, databasePITROutput, error) {
		status, err := client.GetPITRStatus(ctx, in.Name)
		if err != nil {
			return nil, databasePITROutput{}, fmt.Errorf("get point-in-time restore status for database %q: %w", in.Name, err)
		}
		return nil, databasePITROutput{
			Enabled: status.Enabled, RestoreMode: status.RestoreMode,
			WindowStart: status.WindowStart, WindowEnd: status.WindowEnd, WindowError: status.WindowError,
		}, nil
	})
}

type backupVerificationsInput struct {
	Name     string `json:"name" jsonschema:"database name, or app name with volume"`
	Volume   string `json:"volume,omitempty" jsonschema:"app volume, for a volume backup"`
	BackupID string `json:"backup_id" jsonschema:"backup id"`
}

type databaseBackupsInput struct {
	Name  string `json:"name" jsonschema:"database name"`
	Limit int    `json:"limit,omitempty"`
}

type createDatabaseBackupInput struct {
	Name     string `json:"name" jsonschema:"database name"`
	TargetID string `json:"target_id,omitempty" jsonschema:"optional when only one exists"`
}

// databaseBackupOutput is a slim view of a backup so the tools stay cheap to list.
type databaseBackupOutput struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	Error      string `json:"error,omitempty"`
}

func slimDatabaseBackup(h apiclient.BackupHistoryResource) databaseBackupOutput {
	return databaseBackupOutput{ID: h.ID, Status: h.Status, StartedAt: h.StartedAt, FinishedAt: h.FinishedAt, SizeBytes: h.SizeBytes, Error: h.Error}
}

func registerDatabaseBackupTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_database_backups",
		Description: "A database's backups, newest first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseBackupsInput) (*mcp.CallToolResult, []databaseBackupOutput, error) {
		history, err := client.ListBackups(ctx, in.Name, apiclient.ListBackupsOptions{Limit: in.Limit})
		if err != nil {
			return nil, nil, fmt.Errorf("list backups of database %q: %w", in.Name, err)
		}
		out := make([]databaseBackupOutput, 0, len(history))
		for _, h := range history {
			out = append(out, slimDatabaseBackup(h))
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "create_database_backup",
		Description: "Start a database backup. Poll list_database_backups.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createDatabaseBackupInput) (*mcp.CallToolResult, databaseBackupOutput, error) {
		target := in.TargetID
		if target == "" {
			var err error
			if target, err = onlyBackupTarget(ctx, client); err != nil {
				return nil, databaseBackupOutput{}, err
			}
		}
		started, err := client.TriggerBackup(ctx, in.Name, target)
		if err != nil {
			return nil, databaseBackupOutput{}, fmt.Errorf("back up database %q: %w", in.Name, err)
		}
		return nil, slimDatabaseBackup(started), nil
	})
}

// onlyBackupTarget never guesses between several targets, since they can differ in cost and region.
func onlyBackupTarget(ctx context.Context, client *apiclient.Client) (string, error) {
	targets, err := client.ListBackupTargets(ctx)
	if err != nil {
		return "", fmt.Errorf("list backup targets: %w", err)
	}
	switch len(targets) {
	case 0:
		return "", errors.New("no backup target is configured, add one first")
	case 1:
		return targets[0].ID, nil
	}
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID)
	}
	return "", fmt.Errorf("several backup targets exist, set target_id to one of: %s", strings.Join(ids, ", "))
}
