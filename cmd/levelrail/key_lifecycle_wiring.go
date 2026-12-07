package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/keyreminder"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// startKeyLifecycle enables the encryption key routes and the max-age
// reminder. Skipped without a master key: nothing to rotate then.
func startKeyLifecycle(ctx context.Context, logger *slog.Logger, db *store.DB, manager *secrets.Manager, channels *alerting.DB, notifier keyreminder.Notifier, router *api.Router) {
	if manager == nil {
		return
	}
	router.SetEncryptionKeys(secrets.NewDEKRotator(manager, db, logger), db)
	router.SetEncryptionKeyDrill(keyDrill{manager: manager})
	if svc := router.RuntimeSettings(); svc != nil {
		secrets.SetDrillFailedNamesMaxSource(func() int {
			return svc.Int(context.Background(), runtimesettings.KeySecretsDrillFailedNamesMax)
		})
	}
	reminder := &keyreminder.Reminder{Source: keyReminderSource{db: db, manager: manager}, Channels: channels, Notifier: notifier, Logger: logger}
	footprint.Schedule(ctx, "keyreminder", keyreminder.DefaultInterval, logger, reminder.Tick)
}

// keyDrill confines key file paths to the data directory and the backup root.
type keyDrill struct{ manager *secrets.Manager }

func (d keyDrill) roots() []string {
	return []string{dataDirFromEnv(), backup.ResolvedLocalRoot()}
}

func (d keyDrill) open(ctx context.Context) func(string) (string, error) {
	return func(raw string) (string, error) { return openMasterKeyMaterial(ctx, raw, os.Getenv) }
}

func (d keyDrill) Drill(ctx context.Context, candidateKeyFile string) (secrets.DrillReport, error) {
	var candidate *secrets.MasterKey
	if candidateKeyFile != "" {
		mk, err := secrets.LoadKeyFile(candidateKeyFile, d.roots(), d.open(ctx))
		if err != nil {
			return secrets.DrillReport{}, err
		}
		candidate = mk
	}
	return d.manager.Drill(ctx, candidate)
}

// EscrowCheck defaults to master.key under the backup root when no path is given.
func (d keyDrill) EscrowCheck(ctx context.Context, path string) (secrets.EscrowReport, error) {
	sent := path
	if path == "" {
		path = filepath.Join(backup.ResolvedLocalRoot(), masterKeyFilename)
	}
	rep, err := secrets.CheckEscrow(path, d.roots(), d.open(ctx), d.manager.ActiveKey())
	if sent == "" {
		rep.Path = masterKeyFilename
	}
	return rep, err
}

type keyReminderSource struct {
	db      *store.DB
	manager *secrets.Manager
}

func (s keyReminderSource) GetSecretKeyPolicy(ctx context.Context) (store.SecretKeyPolicy, error) {
	return s.db.GetSecretKeyPolicy(ctx)
}

func (s keyReminderSource) MarkSecretKeyReminded(ctx context.Context, at time.Time) error {
	return s.db.MarkSecretKeyReminded(ctx, at)
}

func (s keyReminderSource) ListServiceDEKStatus(ctx context.Context) ([]store.ServiceDEKStatus, error) {
	return s.db.ListServiceDEKStatus(ctx)
}

func (s keyReminderSource) GetMasterKeyRotatedAt(ctx context.Context) (time.Time, bool, error) {
	return s.manager.GetMasterKeyRotatedAt(ctx)
}
