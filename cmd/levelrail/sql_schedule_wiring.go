package main

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/store"
)

// startSQLSchedules starts the scheduled SQL loop once a database has a schedule, paused or not, since a paused one can
// still be run by hand. The returned func waits a bounded
// time for running statements to be recorded, and belongs before the stores close.
func startSQLSchedules(ctx context.Context, logger *slog.Logger, db *store.DB, rt *api.Router) (wait func()) {
	// ref: 471849f35026
	hasAny := func(c context.Context) (bool, error) {
		rows, err := db.ListAllDatabaseSQLSchedules(c)
		return len(rows) > 0, err
	}
	start, stopped := lateLoop(func() {
		if err := rt.RunSQLSchedules(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("scheduled SQL stopped", slog.String("error", err.Error()))
		}
	})
	startWhenUsed(ctx, logger, "scheduled SQL", hasAny, start)
	return func() {
		if !stopped(httpShutdownTimeout) {
			logger.Warn("scheduled SQL did not stop before the stores closed")
		}
	}
}

// lateLoop runs loop in the background from the one call of start, which may never come. stopped reports whether the
// loop is over, waiting up to limit; a loop that never started is over.
func lateLoop(loop func()) (start func(), stopped func(limit time.Duration) bool) {
	var started atomic.Bool
	done := make(chan struct{})
	start = func() {
		started.Store(true)
		go func() {
			defer close(done)
			loop()
		}()
	}
	return start, func(limit time.Duration) bool {
		if !started.Load() {
			return true
		}
		select {
		case <-done:
			return true
		case <-time.After(limit):
			return false
		}
	}
}
