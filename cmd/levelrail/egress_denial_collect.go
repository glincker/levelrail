package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/egressdeny"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// startEgressDenialCollector reads app egress sidecar drop sets into the store and serves them from the egress log route.
func startEgressDenialCollector(ctx context.Context, rt egressdeny.Runtime, db *store.DB, router *api.Router, logger *slog.Logger) {
	// ref: 6ea46e003580
	rs := router.RuntimeSettings()
	router.SetEgressDenials(db)
	c := &egressdeny.Collector{
		RT:   rt,
		Sink: db,
		Log:  logger,
		Settings: egressdeny.Settings{
			RetentionHours: func(c context.Context) int { return rs.Int(c, runtimesettings.KeyEgressDenialRetentionHours) },
			MaxRows:        func(c context.Context) int { return rs.Int(c, runtimesettings.KeyEgressDenialMaxRows) },
			AlertWindow: func(c context.Context) time.Duration {
				return time.Duration(rs.Int(c, runtimesettings.KeyEgressDenialAlertWindow)) * time.Minute
			},
			Interval: func(c context.Context) time.Duration {
				return time.Duration(rs.Int(c, runtimesettings.KeyEgressDenialCollectSeconds)) * time.Second
			},
		},
		Notify: func(_ context.Context, app string, o store.EgressDenialObservation) {
			logger.Warn("egress: app tried a destination its allowlist denies",
				slog.String("app", app), slog.String("host", o.Host), slog.Int("port", o.Port))
		},
	}
	go c.Run(ctx)
}

var _ egressdeny.Runtime = (*docker.Client)(nil)
