package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/maintenance"
	"github.com/glincker/levelrail/internal/nodemaint"
	"github.com/glincker/levelrail/internal/store"
)

// startScheduledMaintenance enables the scheduled maintenance routes and
// starts the lead-time announcer, the window silence sync and the timed domain maintenance expiry.
func startScheduledMaintenance(ctx context.Context, logger *slog.Logger, db *store.DB, channels *alerting.DB, notifier maintenance.Notifier, router *api.Router) {
	router.SetScheduledMaintenance(db)
	announcer := &maintenance.Announcer{Store: db, Channels: channels, Notifier: notifier, Logger: logger}
	router.SetMaintenanceBroadcaster(announcer)
	windowSilencer := &maintenance.WindowSilencer{Silences: channels, Windows: db}
	footprint.Schedule(ctx, "maintenance", maintenance.DefaultInterval, logger, func(ctx context.Context) error {
		// Silences first: a slow channel must not keep alerts muted past a window's end.
		return errors.Join(windowSilencer.Tick(ctx), announcer.Tick(ctx))
	})
	expirer := &maintenance.DomainExpirer{Store: db, Silencer: &maintenance.Silencer{Store: channels}, Nudge: router.NudgeReconciler, Logger: logger}
	footprint.Schedule(ctx, "domain maintenance expiry", maintenance.DefaultInterval, logger, expirer.Tick)
}

// startNodeMaintenance applies node maintenance windows each minute and enables their routes.
func startNodeMaintenance(ctx context.Context, logger *slog.Logger, db *store.DB, channels *alerting.DB, router *api.Router) {
	m := &nodemaint.Manager{Store: db, Nodes: db, Alerts: nodeAlertMuter{db: channels}, Drainer: router, Logger: logger}
	router.SetNodeMaintenance(m)
	footprint.Schedule(ctx, "node maintenance", maintenance.DefaultInterval, logger, m.Tick)
}

// nodeAlertMuter turns a node window into a one-run alert maintenance window: the cron fires at the
// start minute and the duration reaches the end, and Unmute removes it so it never recurs yearly.
type nodeAlertMuter struct{ db *alerting.DB }

func (m nodeAlertMuter) Mute(ctx context.Context, id, nodeID string, from, until time.Time) error {
	start := from.UTC().Truncate(time.Minute)
	return m.db.SaveMaintenanceWindow(ctx, alerting.MaintenanceWindow{
		ID: id, Name: "node maintenance " + nodeID, Scope: alerting.ScopeNode, Targets: []string{nodeID},
		Cron:     fmt.Sprintf("%d %d %d %d *", start.Minute(), start.Hour(), start.Day(), int(start.Month())),
		Duration: until.Sub(start), Timezone: "UTC", Enabled: true, CreatedBy: "node maintenance",
	})
}

func (m nodeAlertMuter) Unmute(ctx context.Context, id string) error {
	return m.db.DeleteMaintenanceWindow(ctx, id)
}
