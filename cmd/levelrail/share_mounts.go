package main

import (
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sharemount"
	"github.com/glincker/levelrail/internal/store"
)

// newShareMounts keeps a nil manager a nil interface: without a master key only NFS mounts.
func newShareMounts(db *store.DB, manager *secrets.Manager) *sharemount.Service {
	// ref: e75164b7b615
	if manager == nil {
		return sharemount.New(db, nil)
	}
	return sharemount.New(db, manager)
}
