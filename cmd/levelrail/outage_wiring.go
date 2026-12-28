package main

import (
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/outage"
	"github.com/glincker/levelrail/internal/store"
)

// outageOption wires outage records; boot starts the watch once the router exists.
func outageOption(db *store.DB) api.Option {
	// ref: 5e5c3cbf653f
	return api.WithOutageWatch(&outage.Watcher{Store: db, BootTime: outage.ProcBootTime})
}
