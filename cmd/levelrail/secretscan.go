package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func newSecretScanService(db *store.DB, logger *slog.Logger) *secretscan.Service {
	return secretscan.New(secretscan.NewSQLStore(db), secretscan.LimitsFromEnv(os.LookupEnv), logger)
}

// secretScanHook adapts the service to the deploy pipeline's hook.
type secretScanHook struct {
	svc      *secretscan.Service
	settings *runtimesettings.Service
}

func (h secretScanHook) ImageScanEnabled(ctx context.Context) bool {
	return h.settings != nil && h.settings.Bool(ctx, runtimesettings.KeyDeployImageConfigScan)
}

func (h secretScanHook) AfterImage(ctx context.Context, app, attemptID string, env map[string]string, imageEnv, history []string) error {
	return h.svc.BeforeDeploy(ctx, secretscan.Input{App: app, AttemptID: attemptID, Env: env, ImageEnv: imageEnv, ImageHistory: history})
}

func (h secretScanHook) BeforeDeploy(ctx context.Context, app, attemptID, root string, env map[string]string) error {
	depth := 0
	if h.settings != nil {
		depth = h.settings.Int(ctx, runtimesettings.KeyDeployHistoryScanDepth)
	}
	return h.svc.BeforeDeploy(ctx, secretscan.Input{App: app, AttemptID: attemptID, Root: root, Env: env, HistoryDepth: depth})
}

func secretScanDeployOptions(db *store.DB, logger *slog.Logger) []deploy.Option {
	return []deploy.Option{deploy.WithSecretScan(secretScanHook{svc: newSecretScanService(db, logger), settings: runtimesettings.New(db, os.LookupEnv)})}
}
