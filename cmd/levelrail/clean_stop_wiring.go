package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/cleanstop"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func newStopRecorder(db *store.DB, containers docker.ExitStateInspector, settings func() *runtimesettings.Service, logger *slog.Logger) *cleanstop.Recorder {
	// ref: 22c86f0af891
	grace := application.StopGraceFromEnv(os.Getenv)
	return cleanstop.NewRecorder(db, cleanstop.Policy{
		Inspect: containers.InspectExitState,
		Wait: func(ctx context.Context, app string) int {
			if svc, err := db.GetDesiredService(ctx, app); err == nil && svc.Runtime != nil && svc.Runtime.StopTimeout != nil {
				return max(*svc.Runtime.StopTimeout, int(grace.Seconds()))
			}
			return int(grace.Seconds())
		},
		UnhealthyWindow: func(ctx context.Context) time.Duration {
			return settings().Duration(ctx, runtimesettings.KeyCleanStopUnhealthyWindow)
		},
	}, logger)
}
