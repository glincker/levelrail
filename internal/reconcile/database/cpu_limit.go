package database

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
)

// WithNodeCPULimit tells the controller how remote nodes enforce CPU limits.
func WithNodeCPULimit(support func(nodeID string) docker.CPULimitSupport) Option {
	return func(c *Controller) { c.nodeCPULimit = support }
}

func (c *Controller) noteCPUWeight(ctx context.Context, res reconcile.Result) reconcile.Result {
	desired, err := c.store.GetDesiredDatabase(ctx, c.dbName)
	if err != nil || desired.Resources == nil || desired.Resources.NanoCPUs <= 0 {
		return res
	}
	return reconcile.WithCPULimitCondition(res, docker.CPULimitSupportFor(ctx, c.runtime, desired.NodeID, c.nodeCPULimit))
}
