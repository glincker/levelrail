package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// attachVolumeProtection lets the backup scheduler protect new volumes and maintain repositories.
func attachVolumeProtection(s *backup.Scheduler, router *api.Router, db *store.DB, runner *backup.Runner, logger *slog.Logger) {
	// ref: 9e4a89ffebfd
	live := router.RuntimeSettings
	s.PruneAudit = db
	s.PruneNoticeAbove = func(ctx context.Context) int {
		return live().Int(ctx, runtimesettings.KeyBackupRetentionNoticeAbove)
	}
	s.Protector = &backup.VolumeProtector{
		Store:  db,
		Logger: logger,
		Enabled: func(ctx context.Context) bool {
			return live().Bool(ctx, runtimesettings.KeyBackupAutoProtectVolumes)
		},
		PreferredTarget: func(ctx context.Context) string {
			return live().String(ctx, runtimesettings.KeyBackupAutoProtectTarget)
		},
		Schedule: func(context.Context) string { return api.DefaultBackupSchedule() },
		Retention: func(ctx context.Context) backup.RetentionPolicy {
			return backup.RetentionPolicy{
				Daily:   live().Int(ctx, runtimesettings.KeyBackupAutoProtectKeepDaily),
				Weekly:  live().Int(ctx, runtimesettings.KeyBackupAutoProtectKeepWeekly),
				Monthly: live().Int(ctx, runtimesettings.KeyBackupAutoProtectKeepMonthly),
			}
		},
	}
	if runner.Restic == nil {
		return
	}
	s.Maintenance = &backup.RepositoryMaintenance{
		Store:   db,
		Repo:    runner.Restic,
		Resolve: runner.ResolveDestination,
		Logger:  logger,
		Interval: func(ctx context.Context) time.Duration {
			return time.Duration(live().Int(ctx, runtimesettings.KeyBackupRepoCheckIntervalHours)) * time.Hour
		},
		Subsets: func(ctx context.Context) int {
			return live().Int(ctx, runtimesettings.KeyBackupRepoCheckSubsets)
		},
	}
}

// volumesAwaitProtection wakes the backup loops once a new volume has somewhere to go.
func volumesAwaitProtection(ctx context.Context, db *store.DB) (bool, error) {
	pending, err := db.HasPendingVolumeProtections(ctx)
	if err != nil || !pending {
		return false, err
	}
	targets, err := db.ListBackupTargets(ctx)
	return len(targets) > 0, err
}
