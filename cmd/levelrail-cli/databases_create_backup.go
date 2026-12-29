package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/cronexpr"
)

// createBackupFlags is the backup schedule asked for on databases create.
type createBackupFlags struct{ schedule, target string }

// check refuses bad input before any request: the create call stores a schedule as given.
func (f createBackupFlags) check() error {
	// ref: e34976cb6d4f
	if f.schedule == "" {
		if f.target != "" {
			return newValidationError("--backup-target needs --backup-schedule")
		}
		return nil
	}
	if err := cronexpr.Validate(f.schedule, time.UTC, time.Now()); err != nil {
		return newValidationError("--backup-schedule: %s", err)
	}
	return nil
}

// apply puts the schedule on plan, picking the only backup target when none was named.
func (f createBackupFlags) apply(ctx context.Context, client *Client, prog string, plan *databaseResource) error {
	if f.schedule == "" {
		return nil
	}
	target := f.target
	if target == "" {
		targets, err := client.ListBackupTargets(ctx)
		if err != nil {
			return fmt.Errorf("list backup targets: %w", err)
		}
		switch len(targets) {
		case 0:
			return newValidationError("no backup target yet, nothing was created: add one with %s backup-targets create", prog)
		case 1:
			target = targets[0].ID
		default:
			ids := make([]string, 0, len(targets))
			for _, t := range targets {
				ids = append(ids, t.ID+" ("+t.Name+")")
			}
			return newValidationError("pick one with --backup-target: %s", strings.Join(ids, ", "))
		}
	}
	plan.BackupTargetID, plan.BackupSchedule = target, f.schedule
	return nil
}
