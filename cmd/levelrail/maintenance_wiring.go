package main

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/maintenance"
	"github.com/glincker/levelrail/internal/store"
)

// startScheduledMaintenance enables the scheduled maintenance routes and
// starts the lead-time announcer and the timed domain maintenance expiry.
func startScheduledMaintenance(ctx context.Context, logger *slog.Logger, db *store.DB, channels *alerting.DB, notifier maintenance.Notifier, router *api.Router) {
	router.SetScheduledMaintenance(db)
	announcer := &maintenance.Announcer{Store: db, Channels: channels, Notifier: notifier, Logger: logger}
	footprint.Schedule(ctx, "maintenance", maintenance.DefaultInterval, logger, announcer.Tick)
	expirer := &maintenance.DomainExpirer{Store: db, Silencer: &maintenance.Silencer{Store: channels}, Nudge: router.NudgeReconciler, Logger: logger}
	footprint.Schedule(ctx, "domain maintenance expiry", maintenance.DefaultInterval, logger, expirer.Tick)
}
