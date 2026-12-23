package database

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
)

// WithNodeCPUQuota tells the controller which remote nodes cannot cap CPU time.
func WithNodeCPUQuota(missing func(nodeID string) bool) Option {
	return func(c *Controller) { c.nodeCPUQuotaMissing = missing }
}

func (c *Controller) noteCPUWeight(ctx context.Context, res reconcile.Result) reconcile.Result {
	desired, err := c.store.GetDesiredDatabase(ctx, c.dbName)
	if err != nil || desired.Resources == nil || desired.Resources.NanoCPUs <= 0 ||
		!docker.CPUQuotaMissing(ctx, c.runtime, desired.NodeID, c.nodeCPUQuotaMissing) {
		return res
	}
	return reconcile.WithCPUWeightCondition(res, docker.CPUWeightMessage)
}
