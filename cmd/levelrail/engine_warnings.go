package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/core"
)

// warnEngineFeatures waits for the engine to start, then logs features that nothing will act on.
func warnEngineFeatures(ctx context.Context, logger *slog.Logger, router *api.Router) {
	// ref: 322f24334808
	select {
	case <-ctx.Done():
		return
	case <-time.After(core.LoadConfig(os.Getenv).StartTimeout):
	}
	for _, w := range router.EngineFeatureWarnings(ctx) {
		logger.Warn(w)
	}
}
