package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

const restorePlanLimit = 50

type restoreDatabaseAsNewInput struct {
	Name     string `json:"name" jsonschema:"source database, never written"`
	BackupID string `json:"backup_id" jsonschema:"a succeeded backup of it"`
	NewName  string `json:"new_name" jsonschema:"name of the database to create"`
	Confirm  string `json:"confirm" jsonschema:"must equal name; empty with dry_run"`
	DryRun   bool   `json:"dry_run,omitempty" jsonschema:"only show the plan"`
}

type restoreVolumeAsNewInput struct {
	Name     string `json:"name" jsonschema:"app name"`
	Volume   string `json:"volume" jsonschema:"source volume, never written"`
	BackupID string `json:"backup_id" jsonschema:"a succeeded backup of it"`
	NewName  string `json:"new_name,omitempty" jsonschema:"new volume name, generated when empty"`
	Confirm  string `json:"confirm" jsonschema:"must equal name; empty with dry_run"`
	DryRun   bool   `json:"dry_run,omitempty" jsonschema:"only show the plan"`
}

type restoreAsNewRun struct {
	ID      string `json:"id"`
	NewName string `json:"new_name"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
}

type restoreAsNewOutput struct {
	DryRun    bool              `json:"dry_run"`
	Source    string            `json:"source"`
	BackupID  string            `json:"backup_id"`
	NewName   string            `json:"new_name,omitempty"`
	BackupAt  string            `json:"backup_at,omitempty"`
	SizeBytes int64             `json:"size_bytes,omitempty"`
	RestoreID string            `json:"restore_id,omitempty"`
	Status    string            `json:"status,omitempty"`
	Previous  []restoreAsNewRun `json:"previous,omitempty"`
}

func planRestoreAsNew(out *restoreAsNewOutput, backups []apiclient.BackupHistoryResource) error {
	// ref: cd03f675ab08
	for _, b := range backups {
		if b.ID != out.BackupID {
			continue
		}
		if b.Status != "succeeded" {
			return fmt.Errorf("backup %q has status %q, only a succeeded backup can be restored", b.ID, b.Status)
		}
		out.BackupAt, out.SizeBytes = b.StartedAt, b.SizeBytes
		return nil
	}
	return fmt.Errorf("backup %q is not among the newest %d of %s", out.BackupID, restorePlanLimit, out.Source)
}

func registerRestoreAsNewTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "restore_database_as_new",
		Description: "Restore a backup into a new database; the source is untouched. dry_run shows the plan and earlier restores with status. Needs confirm equal to name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in restoreDatabaseAsNewInput) (*mcp.CallToolResult, restoreAsNewOutput, error) {
		out := restoreAsNewOutput{DryRun: in.DryRun, Source: in.Name, BackupID: in.BackupID, NewName: in.NewName}
		if strings.TrimSpace(in.NewName) == "" {
			return nil, restoreAsNewOutput{}, errors.New("restore_database_as_new: new_name is required")
		}
		if in.DryRun {
			backups, err := client.ListBackups(ctx, in.Name, apiclient.ListBackupsOptions{Limit: restorePlanLimit})
			if err != nil {
				return nil, restoreAsNewOutput{}, fmt.Errorf("list backups of database %q: %w", in.Name, err)
			}
			if err := planRestoreAsNew(&out, backups); err != nil {
				return nil, restoreAsNewOutput{}, err
			}
			runs, err := client.ListCloneRestores(ctx, in.Name)
			if err != nil {
				return nil, restoreAsNewOutput{}, fmt.Errorf("list restores of database %q: %w", in.Name, err)
			}
			for _, r := range runs {
				out.Previous = append(out.Previous, restoreAsNewRun{ID: r.ID, NewName: r.NewDatabaseName, Status: r.Status, Error: r.Error})
			}
			return nil, out, nil
		}
		if err := requireConfirm("restore_database_as_new", "name", in.Name, in.Confirm); err != nil {
			return nil, restoreAsNewOutput{}, err
		}
		r, err := client.TriggerCloneRestore(ctx, in.Name, apiclient.TriggerCloneRestoreRequest{BackupID: in.BackupID, NewName: in.NewName})
		if err != nil {
			return nil, restoreAsNewOutput{}, fmt.Errorf("restore database %q as %q: %w", in.Name, in.NewName, err)
		}
		out.RestoreID, out.Status = r.ID, r.Status
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "restore_volume_as_new",
		Description: "Restore a volume backup into a new volume; the source is untouched. dry_run shows the plan and earlier restores with status. Needs confirm equal to name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in restoreVolumeAsNewInput) (*mcp.CallToolResult, restoreAsNewOutput, error) {
		out := restoreAsNewOutput{DryRun: in.DryRun, Source: in.Name + "/" + in.Volume, BackupID: in.BackupID, NewName: in.NewName}
		if in.DryRun {
			backups, err := client.ListVolumeBackups(ctx, in.Name, in.Volume, apiclient.ListBackupsOptions{Limit: restorePlanLimit})
			if err != nil {
				return nil, restoreAsNewOutput{}, fmt.Errorf("list backups of volume %q: %w", out.Source, err)
			}
			if err := planRestoreAsNew(&out, backups); err != nil {
				return nil, restoreAsNewOutput{}, err
			}
			runs, err := client.ListVolumeCloneRestores(ctx, in.Name, in.Volume)
			if err != nil {
				return nil, restoreAsNewOutput{}, fmt.Errorf("list restores of volume %q: %w", out.Source, err)
			}
			for _, r := range runs {
				out.Previous = append(out.Previous, restoreAsNewRun{ID: r.ID, NewName: r.NewVolumeName, Status: r.Status, Error: r.Error})
			}
			return nil, out, nil
		}
		if err := requireConfirm("restore_volume_as_new", "name", in.Name, in.Confirm); err != nil {
			return nil, restoreAsNewOutput{}, err
		}
		r, err := client.TriggerVolumeCloneRestore(ctx, in.Name, in.Volume, apiclient.TriggerVolumeCloneRestoreRequest{BackupID: in.BackupID, NewVolumeName: in.NewName})
		if err != nil {
			return nil, restoreAsNewOutput{}, fmt.Errorf("restore volume %q as new: %w", out.Source, err)
		}
		out.RestoreID, out.Status, out.NewName = r.ID, r.Status, r.NewVolumeName
		return nil, out, nil
	})
}
