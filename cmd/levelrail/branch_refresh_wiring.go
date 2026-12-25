package main

import (
	"context"
	"errors"
	"log/slog"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/store"
)

// startBranchRefreshes starts the branch refresh loop once a branch has a schedule or a run was cut off by a restart.
// The returned func waits a bounded time for running refreshes to be recorded, and belongs before the stores close.
func startBranchRefreshes(ctx context.Context, logger *slog.Logger, db *store.DB, rt *api.Router) (wait func()) {
	// ref: 5ab981ad0fd0
	start, stopped := lateLoop(func() {
		if err := rt.RunBranchRefreshes(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("branch refresh stopped", slog.String("error", err.Error()))
		}
	})
	startWhenUsed(ctx, logger, "branch refresh", db.HasDatabaseBranchRefreshWork, start)
	return func() {
		if !stopped(httpShutdownTimeout) {
			logger.Warn("branch refresh did not stop before the stores closed")
		}
	}
}
