package application

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

// WithHomeNode names the node the caller picked the runtime for. A pass that finds the
// service placed elsewhere does nothing: its runtime belongs to the old node.
func WithHomeNode(nodeID string) Option {
	// ref: e8bdbbeb466a
	return func(ctrl *Controller) { ctrl.ExpectHome(nodeID) }
}

// ExpectHome is WithHomeNode for a wrapper that learns the home after the controller is built.
func (c *Controller) ExpectHome(nodeID string) { c.homeNode = &nodeID }

func (c *Controller) builtForOtherHome(desired *store.DesiredService) bool {
	return desired != nil && c.homeNode != nil && *c.homeNode != desired.NodeID
}

// mayCreate re-reads desired state right before a create, because a move or a stop may have
// cleaned this node while the pass was still pulling. A read error leaves the decision to the pass end.
func (c *Controller) mayCreate(ctx context.Context, began *store.DesiredService) bool {
	now, err := c.store.GetDesiredService(ctx, c.serviceName)
	if err != nil || now == nil {
		return true
	}
	return now.NodeID == began.NodeID && !now.Suspended && now.MaintenanceHold == ""
}
