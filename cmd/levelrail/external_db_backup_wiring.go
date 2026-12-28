package main

import (
	"context"
	"errors"
	"log/slog"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/extdb"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// externalDBBackupOption wires backups of external databases and starts their schedule loop.
// It is a no-op without a master key, like the other backup options.
func externalDBBackupOption(ctx context.Context, db *store.DB, client *docker.Client, registry *agent.Registry,
	runner *backup.Runner, passwords extdb.PasswordSource, identities []age.Identity, logger *slog.Logger) api.Option {
	if runner == nil {
		return func(*api.Router) {}
	}
	storage := routedStorage(registry)
	ext := &backup.ExternalDBRunner{
		Runner: runner, Store: db, Passwords: passwords,
		Runtimes: func(nodeID string) (docker.Runtime, error) {
			return resolveNodeTransport(client, registry, nodeID)
		},
		Deleter: storage, Downloader: storage, Identities: identities,
		Scratch: client, ScratchRestorer: &backup.ContainerRestorer{Runtime: client, Fences: db},
		Logger: logger,
	}
	go func() {
		if err := db.FailInterruptedExternalRuns(ctx); err != nil {
			logger.Warn("external database backups: recovery failed", slog.String("error", err.Error()))
		}
		ext.SweepScratch(ctx)
		err := footprint.Every(ctx, "external database backups", ticker.Safe(backupSchedulerInterval(logger), ticker.DefaultInterval), logger, ext.Tick)
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("external database backup scheduler stopped", slog.String("error", err.Error()))
		}
	}()
	return api.WithExternalDBBackups(db, ext)
}

// ref: dcf82ae2414a
