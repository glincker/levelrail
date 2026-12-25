package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// startLANNames keeps the .local app names answered; nothing runs until the feature is on.
func startLANNames(ctx context.Context, logger *slog.Logger, router *api.Router) {
	// ref: cd5156a3cfb5
	every := func() time.Duration {
		return router.RuntimeSettings().Duration(ctx, runtimesettings.KeyLANNamesRefreshInterval)
	}
	startWhenConfiguredLive(ctx, every, router.LANNamesNeeded, func() {
		go router.RunLANNames(ctx)
		logger.Info("watching app names for the local network")
	})
}
