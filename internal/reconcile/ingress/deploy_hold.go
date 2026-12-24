package ingress

import (
	"context"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// WithDeployHold wires the tracker that pauses requests during a stop-first
// deploy; on is read every pass. A nil tracker keeps the plain 503 page.
func WithDeployHold(holds *ingress.DeployHolds, on func(context.Context) bool) Option {
	return func(c *Controller) { c.deployHolds, c.deployHoldOn = holds, on }
}

// beginDeployHoldPass must run before the pass reads any container state.
func (c *Controller) beginDeployHoldPass() ingress.DeployHoldPass {
	if c.deployHolds == nil {
		return ingress.DeployHoldPass{}
	}
	return c.deployHolds.BeginPass()
}

func (c *Controller) deployHoldEnabled(ctx context.Context) bool {
	return c.deployHolds != nil && c.deployHoldOn != nil && c.deployHoldOn(ctx)
}

// deployHoldFor is the pause handler a serving route carries, only for apps
// whose deploys can stop the old release first.
func deployHoldFor(on bool, svc store.DesiredService) *ingress.DeployHoldRoute {
	if !on || !application.MayStopFirst(&svc) {
		return nil
	}
	return &ingress.DeployHoldRoute{App: svc.Name}
}

// deployHeld reports that svc has no backend because its deploy is between releases.
func (c *Controller) deployHeld(on bool, svc store.DesiredService) bool {
	return on && !svc.Suspended && svc.Replicas != 0 && c.deployHolds.Active(svc.Name)
}
