package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"

	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/secrets"
)

// setupIngressSnapshot keeps the last applied route table on disk and serves it
// right away, so a restarted process answers before its first reconcile pass.
func setupIngressSnapshot(ctx context.Context, logger *slog.Logger, driver *ingressdriver.Driver, certs ingressdriver.CertStore, sm *secrets.Manager, edge ingressEdge) func() ingressdriver.SnapshotStatus {
	status := driver.SnapshotStatus
	key := sm.DeriveKey(ingressdriver.SnapshotKeyPurpose)
	if key == nil {
		logger.Info("ingress route snapshot is off: no master key loaded to seal it")
		return status
	}
	store, err := ingressdriver.NewSnapshotStore(filepath.Join(dataDirFromEnv(), ingressdriver.SnapshotFilename), key)
	if err != nil {
		logger.Warn("ingress route snapshot is off", slog.String("error", err.Error()))
		return status
	}
	// A snapshot saved by an older version can still name an open admin port.
	driver.SetAdminListen(ingressAdminListen())
	driver.SetSnapshot(store, edge.inherited.Fingerprint())
	ingressdriver.SetActiveCertStorage(ingressdriver.NewSQLiteStorage(certs, logger))
	if _, err := driver.RestoreSnapshot(ctx); err != nil {
		// A stale snapshot (listeners changed since) is routine; only corruption or I/O is a real fault.
		level := slog.LevelWarn
		if errors.Is(err, ingressdriver.ErrSnapshotStale) {
			level = slog.LevelInfo
		}
		logger.Log(ctx, level, "ingress route snapshot not used, waiting for the first reconcile", slog.String("error", err.Error()))
	}
	return status
}
