package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// startBackupSizeSampling records each target's size a few times a day for the forecast.
func startBackupSizeSampling(ctx context.Context, db *store.DB, logger *slog.Logger) {
	// ref: d6e4e7ad3d3b
	tick := func(ctx context.Context) error {
		targets, err := db.ListBackupTargets(ctx)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(targets))
		for _, t := range targets {
			ids = append(ids, t.ID)
		}
		return backup.SampleTargetSizes(ctx, db, ids, time.Now())
	}
	go func() {
		err := footprint.Every(ctx, "backup size samples", ticker.Safe(6*time.Hour, ticker.DefaultInterval), logger, tick)
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("backup size sampling stopped", slog.String("error", err.Error()))
		}
	}()
}
