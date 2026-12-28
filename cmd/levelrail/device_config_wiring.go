package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/deviceconfig"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// deviceConfigOption wires router and switch config backups and starts their schedule loop.
// It is a no-op without a master key, since both credentials and exports are encrypted.
func deviceConfigOption(ctx context.Context, db *store.DB, manager *secrets.Manager, logger *slog.Logger) api.Option {
	// ref: 0591a5a28662
	startBackupSizeSampling(ctx, db, logger)
	if manager == nil {
		return func(*api.Router) {}
	}
	settings := runtimesettings.New(db, os.LookupEnv)
	svc := &deviceconfig.Service{
		Store: db, Secrets: manager, Logger: logger,
		Limits: func(ctx context.Context) deviceconfig.Limits {
			return deviceconfig.Limits{
				Timeout:  settings.Duration(ctx, runtimesettings.KeyDeviceConfigTimeout),
				MaxBytes: int64(settings.Limit(ctx, runtimesettings.KeyDeviceConfigMaxBytes)),
			}
		},
	}
	go func() {
		err := footprint.Every(ctx, "device config backups", ticker.Safe(time.Minute*15, ticker.DefaultInterval), logger, svc.Tick)
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("device config backup scheduler stopped", slog.String("error", err.Error()))
		}
	}()
	return api.WithDeviceConfigBackups(svc)
}
