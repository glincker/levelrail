package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type setBackupScheduleInput struct {
	Name     string `json:"name" jsonschema:"database name"`
	Schedule string `json:"schedule" jsonschema:"cron"`
	TargetID string `json:"target_id,omitempty" jsonschema:"optional when only one exists"`
}

type backupPausedInput struct {
	Name    string `json:"name" jsonschema:"database name"`
	Paused  bool   `json:"paused" jsonschema:"false resumes"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"must be true to pause"`
}

type cancelBackupRunInput struct {
	ID      string `json:"id" jsonschema:"backup, drill or restore run id"`
	Confirm bool   `json:"confirm" jsonschema:"must be true"`
}

type backupScheduleOutput struct {
	Schedule string `json:"schedule,omitempty"`
	TargetID string `json:"target_id,omitempty"`
	Paused   bool   `json:"paused"`
}

type cancelBackupRunOutput struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func scheduleOutput(s apiclient.BackupScheduleResource) backupScheduleOutput {
	// ref: 248a575187ba
	return backupScheduleOutput{Schedule: s.Schedule, TargetID: s.TargetID, Paused: s.Paused}
}

func registerBackupScheduleTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "set_database_backup_schedule",
		Description: "Schedule a database's backups.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setBackupScheduleInput) (*mcp.CallToolResult, backupScheduleOutput, error) {
		// Retention and timezone are carried over, so changing the time never drops them.
		db, err := client.GetDatabase(ctx, in.Name)
		if err != nil {
			return nil, backupScheduleOutput{}, fmt.Errorf("read database %q: %w", in.Name, err)
		}
		target := in.TargetID
		if target == "" {
			target = db.BackupTargetID
		}
		if target == "" {
			if target, err = onlyBackupTarget(ctx, client); err != nil {
				return nil, backupScheduleOutput{}, err
			}
		}
		set, err := client.SetBackupSchedule(ctx, in.Name, apiclient.SetBackupScheduleRequest{
			TargetID: target, Schedule: in.Schedule,
			Retain: db.BackupRetain, RetainDays: db.BackupRetainDays, Timezone: db.BackupTimezone,
			// A scheduled database that keeps everything must stay that way.
			KeepRetention: db.BackupSchedule != "",
		})
		if err != nil {
			return nil, backupScheduleOutput{}, fmt.Errorf("schedule backups of database %q: %w", in.Name, err)
		}
		return nil, scheduleOutput(set), nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_database_backup_paused",
		Description: "Pause or resume scheduled backups.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in backupPausedInput) (*mcp.CallToolResult, backupScheduleOutput, error) {
		if in.Paused && !in.Confirm {
			return nil, backupScheduleOutput{}, errors.New("set_database_backup_paused needs confirm=true to pause: no backups run while paused")
		}
		set, err := client.PauseBackupSchedule(ctx, in.Name, in.Paused)
		if err != nil {
			return nil, backupScheduleOutput{}, fmt.Errorf("pause or resume backups of database %q: %w", in.Name, err)
		}
		return nil, scheduleOutput(set), nil
	})

	addTool(server, &mcp.Tool{
		Name:        "cancel_backup_run",
		Description: "Stop a running backup, drill or restore.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cancelBackupRunInput) (*mcp.CallToolResult, cancelBackupRunOutput, error) {
		if !in.Confirm {
			return nil, cancelBackupRunOutput{}, errors.New("cancel_backup_run needs confirm=true: the run cannot be continued")
		}
		res, err := client.CancelBackupRun(ctx, in.ID)
		if err != nil {
			return nil, cancelBackupRunOutput{}, fmt.Errorf("cancel run %q: %w", in.ID, err)
		}
		return nil, cancelBackupRunOutput{ID: res.ID, Status: res.Status}, nil
	})
}
