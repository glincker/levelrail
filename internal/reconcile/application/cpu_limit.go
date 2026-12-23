package application

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// WithNodeCPUQuota tells the controller which remote nodes cannot cap CPU time.
func WithNodeCPUQuota(missing func(nodeID string) bool) Option {
	return func(c *Controller) { c.nodeCPUQuotaMissing = missing }
}

func (c *Controller) noteCPUWeight(ctx context.Context, desired *store.DesiredService, res reconcile.Result) reconcile.Result {
	if desired.Resources == nil || desired.Resources.NanoCPUs <= 0 ||
		!docker.CPUQuotaMissing(ctx, c.runtime, desired.NodeID, c.nodeCPUQuotaMissing) {
		return res
	}
	return reconcile.WithCPUWeightCondition(res, docker.CPUWeightMessage)
}
