package main

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/rollbackref"
	"github.com/glincker/levelrail/internal/store"
)

// localImages is what the guard needs from the control plane's own daemon.
type localImages interface {
	rollbackref.Images
	docker.ImageHolders
}

// wireImageGuard protects rollback images and watches for cleanups run outside the control plane.
// Without a local daemon that supports it, nothing is wired.
func wireImageGuard(ctx context.Context, rt *api.Router, db *store.DB, local docker.Runtime, registry *agent.Registry, gate deployGate, namespace, localNodeID, instanceID string, logger *slog.Logger) {
	// ref: 86af1e330ae1
	images, ok := local.(localImages)
	if !ok {
		return
	}
	// Without an instance id another instance's holders cannot be told apart, so none are managed.
	var holders docker.ImageHolders
	if instanceID != "" {
		holders = images
	}
	if gate.pinner != nil {
		gate.pinner.Holders, gate.pinner.HoldersOn = holders, rt.ImageHoldersEnabled
	}
	rt.SetImageGuard(&rollbackref.Guard{
		Store: db, Images: images, Holders: holders, Namespace: namespace, LocalNodeID: localNodeID,
		HoldersOn: rt.ImageHoldersEnabled, Logger: logger,
		Remote: func(ctx context.Context, nodeID, repo string) ([]string, error) {
			node, err := resolveNodeTransport(local, registry, nodeID)
			if err != nil {
				return nil, err
			}
			list, err := node.ListImages(ctx, repo)
			if err != nil {
				return nil, err
			}
			tags := make([]string, 0, len(list))
			for _, i := range list {
				tags = append(tags, i.Tag)
			}
			return tags, nil
		},
	})
	rt.StartImageGuard(ctx)
}
