package application

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// WithNodeCPULimit tells the controller how remote nodes enforce CPU limits.
func WithNodeCPULimit(support func(nodeID string) docker.CPULimitSupport) Option {
	return func(c *Controller) { c.nodeCPULimit = support }
}

func (c *Controller) noteCPUWeight(ctx context.Context, desired *store.DesiredService, res reconcile.Result) reconcile.Result {
	if desired.Resources == nil || desired.Resources.NanoCPUs <= 0 {
		return res
	}
	return reconcile.WithCPULimitCondition(res, docker.CPULimitSupportFor(ctx, c.runtime, desired.NodeID, c.nodeCPULimit))
}
