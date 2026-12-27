package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbcollation"
	"github.com/glincker/levelrail/internal/dbupgrade"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// startDatabaseUpgrades wires the upgrade advisor, policy API and runner,
// then starts the controller and the optional registry tag refresh.
// Backups need the master key; without it every run fails at its backup step.
func startDatabaseUpgrades(ctx context.Context, logger *slog.Logger, db *store.DB, creds backup.SecretsResolver,
	client *docker.Client, registry *agent.Registry, storage backup.Downloader, nudge func(), backupRunner *backup.Runner, verifyRunner *backup.VerifyRunner,
	alertingDB *alerting.DB, dispatcher *alerting.DeployDispatcher, isLocal func(nodeID string) bool, apiRouter *api.Router) {
	catalog, err := dbupgrade.LoadCatalog()
	if err != nil {
		logger.Error("database upgrades disabled: catalog failed to load", slog.String("error", err.Error()))
		return
	}
	rt := &dbupgrade.DockerRuntime{
		Store: db, Docker: client, Server: upgradeServer(client, registry, isLocal), Nudge: nudge,
		CopyVolume: backup.CopyVolume, WipeVolume: backup.WipeVolume, VolumeHasFiles: backup.VolumeHasFiles,
		StopWait: dbupgrade.DurationFromEnv(dbupgrade.EnvHealthTimeout, dbupgrade.DefaultHealthTimeout, logger),
	}
	if backupRunner != nil {
		rt.Backups = backupRunner
	}
	if verifyRunner != nil {
		rt.Verifier = verifyRunner
	}
	if creds != nil {
		rt.Restorer = &backup.RestoreRunner{
			Store: db, Secrets: creds, Downloader: storage, Restorer: &backup.ContainerRestorer{Runtime: databaseRuntime(db, client, registry), Fences: db},
			Identities: backupIdentities(backupRunner),
		}
	}
	advisor := dbupgrade.Advisor{Catalog: catalog, EOLWarn: dbupgrade.DurationFromEnv(dbupgrade.EnvEOLWarn, dbupgrade.DefaultEOLWarn, logger)}
	runner := &dbupgrade.Runner{
		Store: db, Runtime: rt, Catalog: catalog, Logger: logger, Started: time.Now(),
		Notifier:      dbupgrade.ChannelNotifier{Channels: alertingDB, Sender: dispatcher},
		DashboardURL:  previewURL(db),
		HealthTimeout: dbupgrade.DurationFromEnv(dbupgrade.EnvHealthTimeout, dbupgrade.DefaultHealthTimeout, logger),
		CheckIndexes:  indexNote(databaseRuntime(db, client, registry), runtimesettings.New(db, os.LookupEnv)),
		ServerWait:    dbupgrade.DurationFromEnv(dbupgrade.EnvServerWait, dbupgrade.DefaultServerWait, logger),
		ServerGiveUp:  dbupgrade.DurationFromEnv(dbupgrade.EnvServerGiveUp, dbupgrade.DefaultServerGiveUp, logger),
	}
	manager := &dbupgrade.Manager{
		Store: db, Runner: runner, Advisor: advisor, Logger: logger,
		MinWindowRemaining: dbupgrade.DurationFromEnv(dbupgrade.EnvMinWindowRemaining, dbupgrade.DefaultMinWindowRemaining, logger),
		Unreachable: func(ctx context.Context, d store.DesiredDatabase) string {
			if backup.CheckNoImport(backup.DatabaseBusyKey(d.Name)) != nil {
				return "another job works on this database (a restore, import or index rebuild), wait for it to finish"
			}
			if _, _, err := rt.Server(d.NodeID); err == nil {
				return ""
			}
			server := d.NodeID
			if n, err := db.GetNode(ctx, d.NodeID); err == nil && n.Name != "" {
				server = n.Name
			}
			// The dashboard matches this prefix to offer the server page.
			return "server not connected: this database runs on " + server + ", and an upgrade needs a live connection to it"
		},
	}
	apiRouter.SetDatabaseUpgrader(manager)
	versions := dbupgrade.NewRemoteCatalog(dbupgrade.RemoteConfig{
		Catalog: catalog, DataDir: dataDirFromEnv(), PublicKey: dbupgrade.CatalogPublicKey, Logger: logger,
	})
	apiRouter.SetDatabaseVersionCatalog(versions)
	go versions.Run(ctx)
	// Nothing to upgrade until a database exists.
	startWhenUsed(ctx, logger, "database upgrades", anyRows(db.ListDesiredDatabases), func() {
		go manager.Run(ctx, dbupgrade.DurationFromEnv(dbupgrade.EnvInterval, dbupgrade.DefaultInterval, logger))
	})

	refresher := &dbupgrade.Refresher{Catalog: catalog, Lister: dbupgrade.DockerHubLister{}, Logger: logger,
		FirstDelay: dbupgrade.DurationFromEnv(envRefreshFirstDelay, defaultRefreshFirstDelay, logger)}
	go refresher.Run(ctx, dbupgrade.RefreshIntervalFromEnv(logger))
}

// indexNote checks a database right after its image changed, so the upgrade record says what is left to do.
func indexNote(client *dbRuntime, settings *runtimesettings.Service) func(context.Context, string) (string, error) {
	return func(ctx context.Context, name string) (string, error) {
		limit := settings.DBCollation(ctx).ReadLimit
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		state, err := client.InspectByName(ctx, database.ContainerName(name))
		if err != nil {
			return "", fmt.Errorf("inspect database container: %w", err)
		}
		if state == nil {
			return "", errors.New("the database has no container")
		}
		return dbcollation.Note(ctx, client, state.ID, name, limit)
	}
}

// upgradeServer resolves a database's node to its own Docker. A remote session is returned as is,
// so the runtime can tell a reconnect from the session it started with.
func upgradeServer(client *docker.Client, registry *agent.Registry, isLocal func(nodeID string) bool) func(string) (dbupgrade.VolumeRuntime, bool, error) {
	return func(nodeID string) (dbupgrade.VolumeRuntime, bool, error) {
		if isLocal(nodeID) {
			return client, false, nil
		}
		tp, err := registry.Get(nodeID)
		if err != nil {
			return nil, true, err
		}
		rt, ok := tp.(dbupgrade.VolumeRuntime)
		if !ok {
			return nil, true, fmt.Errorf("the agent on server %s cannot manage volumes", nodeID)
		}
		return rt, true, nil
	}
}

// Tag lists are a transient multi-MB JSON decode, so the first one waits until boot has settled.
const (
	envRefreshFirstDelay     = "APP_DBUPGRADE_REFRESH_FIRST_DELAY"
	defaultRefreshFirstDelay = 10 * time.Minute
)
