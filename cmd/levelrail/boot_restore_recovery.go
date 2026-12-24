package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// recoverInterruptedRestores settles restores and compose backups the previous process left running,
// so they stop blocking a backup target and can be cleaned up. Failures are logged, never fatal.
func recoverInterruptedRestores(ctx context.Context, db *store.DB, logger *slog.Logger) {
	settled, err := db.RecoverInterruptedRuns(ctx, time.Now())
	if err != nil {
		logger.Error("recover interrupted restores", slog.String("error", err.Error()))
	}
	for table, n := range settled {
		logger.Warn("marked runs left running by a previous process as failed", slog.String("table", table), slog.Int64("count", n))
	}
}
