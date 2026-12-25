package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/baseimage"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// baseImageTick is only how often due work is looked for; the check interval is a runtime setting.
const baseImageTick = time.Hour

func startBaseImageChecks(ctx context.Context, logger *slog.Logger, db *store.DB, scans *supplychain.Service, router *api.Router) {
	// ref: f725915b7eda
	checker := &baseimage.Checker{
		Store: db, Resolver: imageupdate.HTTPTagLister{}, Settings: router.RuntimeSettings(), Logger: logger,
	}
	if scans != nil {
		checker.Comparer = scans
	}
	router.SetBaseImages(checker)
	footprint.Schedule(ctx, "base image check", baseImageTick, logger, checker.Pass)
	router.StartBaseImageAutoRebuild(ctx)
}
