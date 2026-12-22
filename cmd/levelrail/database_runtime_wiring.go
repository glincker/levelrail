package main

import (
	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/dbnode"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// databaseRuntime is the one resolver every per-database exec and restart goes through.
func databaseRuntime(db *store.DB, client *docker.Client, registry *agent.Registry) *dbnode.Runtime {
	return dbnode.New(client, db, func(nodeID string) (docker.Runtime, error) {
		return resolveNodeTransport(client, registry, nodeID)
	})
}
