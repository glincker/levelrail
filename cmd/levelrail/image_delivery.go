package main

import (
	"context"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// imageDeliveryOption lets node sessions send images built here, which no registry has.
func imageDeliveryOption(db *store.DB, client *docker.Client) agent.Option {
	if client == nil {
		return func(*agent.Server) {}
	}
	settings := runtimesettings.New(db, nil)
	return agent.WithImageDelivery(agent.ImageDelivery{
		Source: client,
		Built:  db.ImageBuiltHere,
		Limits: func(ctx context.Context) agent.ImageDeliveryLimits {
			return agent.ImageDeliveryLimits{
				Timeout:     settings.Duration(ctx, runtimesettings.KeyImageDeliveryTimeout),
				MaxBytes:    int64(settings.Int(ctx, runtimesettings.KeyImageDeliveryMaxGB)) << 30,
				ChunkBytes:  settings.Int(ctx, runtimesettings.KeyImageDeliveryChunkKB) << 10,
				Concurrency: settings.Int(ctx, runtimesettings.KeyImageDeliveryConcurrency),
			}
		},
		Variant: nodeImageVariant(db, client),
	})
}
