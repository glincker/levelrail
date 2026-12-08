package main

import (
	"os"

	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// newMeshPathResolver reports the WireGuard path to each node for the app
// and ingress controllers and the API. A nil meshCfg yields a resolver that
// says mesh networking is off.
func newMeshPathResolver(meshCfg *meshSetup, db *store.DB) *meshpath.Tracker {
	if meshCfg == nil {
		return meshpath.NewTracker("", nil, db)
	}
	return meshpath.NewTracker(meshCfg.localNodeID, meshCfg.device, db)
}

// meshDatabaseConfig wires cross-node database connections for app controllers.
func meshDatabaseConfig(deps dynamicSourceDeps) application.MeshDatabaseConfig {
	lo, hi := meshpath.DatabasePortRange(os.LookupEnv)
	endpoints := newMeshPathResolver(deps.meshCfg, deps.db)
	return application.MeshDatabaseConfig{
		Endpoints:   endpoints,
		Ports:       deps.db,
		Zone:        deps.meshCfg.resolver.Zone(),
		LocalNodeID: deps.meshCfg.localNodeID,
		MinPort:     lo,
		MaxPort:     hi,
		Copies: database.CopyReader{
			Store: deps.db, Endpoints: endpoints, LocalNodeID: deps.meshCfg.localNodeID, Secrets: copySecrets(deps),
			MaxLagSeconds: databaseCopyLimit(deps, runtimesettings.KeyDatabaseCopyMaxLagSeconds),
		},
	}
}
