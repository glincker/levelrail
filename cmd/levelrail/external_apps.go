package main

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// externalAppSource tells the Docker client which containers no controller may change.
func externalAppSource(db *store.DB) docker.ExternalAppSource {
	return func(ctx context.Context) ([]docker.ExternalApp, error) {
		apps, err := db.ListExternalApps(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]docker.ExternalApp, 0, len(apps))
		for _, a := range apps {
			out = append(out, docker.ExternalApp{Project: a.ComposeProject, Container: a.ContainerName})
		}
		return out, nil
	}
}
