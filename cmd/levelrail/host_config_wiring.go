package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/hostconfig"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// hostConfigOption wires server config snapshots. It is a no-op without a master key.
func hostConfigOption(ctx context.Context, db *store.DB, manager *secrets.Manager, logger *slog.Logger) api.Option {
	// ref: c5745ae8aaf7
	if manager == nil {
		return func(*api.Router) {}
	}
	settings := runtimesettings.New(db, os.LookupEnv)
	svc := &hostconfig.Service{
		Store: db, Secrets: manager, Logger: logger,
		Limits: func(ctx context.Context) hostconfig.Limits {
			return hostconfig.Limits{
				Interval: settings.Duration(ctx, runtimesettings.KeyHostConfigInterval),
				Retain:   settings.Limit(ctx, runtimesettings.KeyHostConfigRetain),
				MaxFile:  int64(settings.Limit(ctx, runtimesettings.KeyHostConfigMaxFile)),
			}
		},
	}
	go func() {
		err := footprint.Every(ctx, "server config snapshots", ticker.Safe(15*time.Minute, ticker.DefaultInterval), logger, svc.Tick)
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("server config snapshot scheduler stopped", slog.String("error", err.Error()))
		}
	}()
	return api.WithHostConfigBackups(svc)
}
