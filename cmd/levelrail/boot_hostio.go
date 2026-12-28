package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// startHostIOTelemetry samples this host's disks and network interfaces.
func (s *bootState) startHostIOTelemetry(resourceID string, db *telemetry.DB, interval time.Duration) {
	// ref: cfcf573961b5
	ctx, logger := s.ctx, s.logger
	collector := telemetry.NewHostIOCollector(resourceID, db, interval, logger)
	go func() {
		if err := collector.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("telemetry host io collector stopped", slog.String("error", err.Error()))
		}
	}()
}
