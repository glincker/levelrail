package main

import (
	"os"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/threat"
)

// threatOption wires hijacked process detection on this host.
func threatOption(db *store.DB, client *docker.Client) api.Option {
	// ref: 9963c7fbbcd2
	if client == nil {
		return func(*api.Router) {}
	}
	return api.WithThreatScan(&threat.Service{Runtime: client, Rules: api.ThreatRules(runtimesettings.New(db, os.LookupEnv))})
}
