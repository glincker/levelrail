package database

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// errPlacedElsewhere ends a pass whose node no longer owns the database. It is not a failure.
var errPlacedElsewhere = errors.New("the database is no longer placed on this node")

// WithHomeNode names the node the caller picked the runtime for. A pass that finds the
// database placed elsewhere does nothing: its runtime belongs to the old node.
func WithHomeNode(nodeID string) Option {
	// ref: d50b3e9bbb53
	return func(c *Controller) { c.homeNode = &nodeID }
}

func (c *Controller) builtForOtherHome(desired *store.DesiredDatabase) bool {
	return c.homeNode != nil && *c.homeNode != desired.NodeID
}

// checkHome re-reads placement right before a create, because a move or a stop may have cleaned
// this node while the pass was still working. A read error leaves the decision to the next pass.
func (c *Controller) checkHome(ctx context.Context) error {
	if c.homeNode == nil {
		return nil
	}
	now, err := c.store.GetDesiredDatabase(ctx, c.dbName)
	if err != nil || now == nil {
		return nil //nolint:nilerr // an unreadable row must not block a create the pass already decided on
	}
	if c.builtForOtherHome(now) || now.Suspended {
		return errPlacedElsewhere
	}
	return nil
}

// reconcileOnce publishes no verdict for a pass the database moved away from.
func (c *Controller) reconcileOnce(ctx context.Context) (reconcile.Result, error) {
	res, err := c.reconcilePlaced(ctx)
	if errors.Is(err, errPlacedElsewhere) {
		return reconcile.Result{}, nil
	}
	return res, err
}
