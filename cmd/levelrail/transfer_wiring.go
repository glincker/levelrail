package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/transfer"
	"github.com/glincker/levelrail/kit/ticker"
)

// transferOption wires monthly transfer accounting and starts its collection loop.
func transferOption(ctx context.Context, db *store.DB, metrics *telemetry.DB, logger *slog.Logger) api.Option {
	// ref: b5cc28c2c4b8
	if metrics == nil {
		return func(*api.Router) {}
	}
	svc := &transfer.Service{Store: db, Metrics: metrics, LocalID: telemetry.LocalNodeID, Logger: logger}
	settings := runtimesettings.New(db, os.LookupEnv)
	svc.HistoryDays = func(ctx context.Context) int { return settings.Int(ctx, runtimesettings.KeyTransferHistoryDays) }
	go func() {
		err := footprint.Every(ctx, "transfer accounting", ticker.Safe(time.Minute*5, ticker.DefaultInterval), logger, svc.Tick)
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("transfer accounting stopped", slog.String("error", err.Error()))
		}
	}()
	return api.WithTransfer(svc)
}
