package main

import (
	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// databaseRuntime is the one resolver every per-database exec and restart goes through.
func databaseRuntime(db *store.DB, client *docker.Client, registry *agent.Registry) *dbRuntime {
	// ref: be03e49efd9d
	return newDBRuntime(client, db, func(nodeID string) (docker.Runtime, error) {
		return resolveNodeTransport(client, registry, nodeID)
	})
}
