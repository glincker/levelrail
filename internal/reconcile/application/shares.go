package application

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ShareMounter mounts an app's network shares on the node behind rt.
type ShareMounter interface {
	EnsureAll(ctx context.Context, rt docker.Runtime, serviceName string) ([]docker.VolumeMount, error)
}

// WithShareMounts mounts attached network shares into the app's containers.
func WithShareMounts(m ShareMounter) Option {
	// ref: 680b9ad32739
	return func(c *Controller) { c.shares = m }
}

// ensureShares fails when any share cannot be mounted, so a release never
// starts writing to an empty local folder in place of the NAS.
func (c *Controller) ensureShares(ctx context.Context, desired *store.DesiredService) ([]docker.VolumeMount, error) {
	if c.shares == nil {
		return nil, nil
	}
	mounts, err := c.shares.EnsureAll(ctx, c.runtime, desired.Name)
	if err != nil {
		return nil, fmt.Errorf("ensure network shares: %w", err)
	}
	return mounts, nil
}
