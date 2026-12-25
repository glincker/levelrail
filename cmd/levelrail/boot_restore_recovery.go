package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/backup"
)

type interruptedRunSettler interface {
	RecoverInterruptedRuns(ctx context.Context, now time.Time) (map[string]int64, error)
}

// recoverInterruptedRestores settles restores, compose backups and volume moves the previous process left running,
// so they stop blocking a backup target and can be cleaned up. Failures are retried, then logged, never fatal.
func recoverInterruptedRestores(ctx context.Context, db interruptedRunSettler, logger *slog.Logger) {
	err := backup.FinishWithRetry(ctx, func() error {
		settled, err := db.RecoverInterruptedRuns(ctx, time.Now())
		for table, n := range settled {
			logger.Warn("marked runs left running by a previous process as failed", slog.String("table", table), slog.Int64("count", n))
		}
		return err
	})
	if err != nil {
		logger.Error("recover interrupted restores", slog.String("error", err.Error()))
	}
}
