package main

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// copySecrets stays a nil interface without a master key.
func copySecrets(deps dynamicSourceDeps) database.CopySecrets {
	if deps.secretsManager == nil {
		return nil
	}
	return deps.secretsManager
}

func databaseCopyLimit(deps dynamicSourceDeps, key string) func(context.Context) int {
	// ref: f99535f78c60
	return func(ctx context.Context) int {
		if svc := deps.settingsService(); svc != nil {
			return svc.Limit(ctx, key)
		}
		return runtimesettings.ClampLimit(key, 0)
	}
}

// databaseCopyControllersFor builds one controller per read copy. An
// unreachable node still gets one, so the copy's state says so.
func databaseCopyControllersFor(ctx context.Context, deps dynamicSourceDeps, databases []store.DesiredDatabase) []reconcile.Controller {
	copies, err := deps.db.ListReplicaDatabaseCopies(ctx)
	if err != nil {
		deps.logger.Warn("skipping database copies for this reconcile pass", slog.String("error", err.Error()))
		return nil
	}
	byName := make(map[string]store.DesiredDatabase, len(databases))
	for _, d := range databases {
		byName[d.Name] = d
	}
	transport := func(nodeID string) docker.Runtime {
		rt, err := resolveNodeTransport(deps.runtime, deps.agentRegistry, runtimeNodeID(deps, nodeID))
		if err != nil {
			return nil
		}
		return rt
	}
	controllers := make([]reconcile.Controller, 0, len(copies))
	for _, c := range copies {
		desired, ok := byName[c.DatabaseName]
		if !ok || desired.Engine != store.EnginePostgres {
			continue
		}
		cfg := database.CopyConfig{
			Database: c.DatabaseName, NodeID: c.NodeID, Zone: c.Zone,
			Store: deps.db, Runtime: transport(c.NodeID), Primary: transport(desired.NodeID),
			Endpoints:       newMeshPathResolver(deps.meshCfg, deps.db),
			SlowQueryMs:     deps.databaseSlowQueryThresholdMs,
			MaxLagSeconds:   databaseCopyLimit(deps, runtimesettings.KeyDatabaseCopyMaxLagSeconds),
			SlotMaxWALMB:    databaseCopyLimit(deps, runtimesettings.KeyDatabaseCopySlotMaxWALMB),
			SlotFreePercent: databaseCopyLimit(deps, runtimesettings.KeyDatabaseCopySlotFreePercent),
			ParamsMaxMemoryMB: func() int {
				if svc := deps.settingsService(); svc != nil {
					return svc.DatabaseParamsMaxMemoryMB(context.Background())
				}
				return 0
			},
		}
		if deps.secretsManager != nil {
			cfg.Secrets = deps.secretsManager
			material, err := tlsMaterialFor(ctx, deps.secretsManager, c.DatabaseName)
			if err != nil {
				// Never fall back to a plaintext copy of a TLS database.
				deps.logger.Warn("skipping database copy: tls material unreadable", slog.String("database", c.DatabaseName), slog.String("error", err.Error()))
				continue
			}
			cfg.TLS = material
		}
		controllers = append(controllers, reconcile.WithRevision(database.NewCopyController(cfg), databaseRevision(desired)+"/"+c.NodeID))
	}
	return controllers
}
