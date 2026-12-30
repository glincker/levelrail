package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// startBackupTargetProbe tests backup targets on an interval so bad credentials show before the next backup.
func startBackupTargetProbe(ctx context.Context, logger *slog.Logger, router *api.Router, store backup.TargetProbeStore, tester backup.TargetConnTester) {
	// ref: 50dfa28dd5fb
	probe := &backup.TargetProbe{
		Store: store, Tester: tester, Logger: logger,
		Interval: func(ctx context.Context) time.Duration {
			return router.RuntimeSettings().Duration(ctx, runtimesettings.KeyBackupTargetProbeInterval)
		},
	}
	router.SetBackupTargetHealth(probe)
	go probe.Run(ctx)
}
