package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/reconcile"
)

// replicaIndexFilter narrows a controller to some replica indexes of its
// service. The zero value means every replica, today's behavior.
type replicaIndexFilter struct {
	set     bool
	indexes []int
	keep    []int
}

// WithReplicaIndexes limits the controller to the given replica indexes,
// keeping each one's original index for naming, hooks and rollout records.
// An empty list makes the controller only remove what its node holds.
func WithReplicaIndexes(indexes []int) Option {
	return func(c *Controller) {
		c.replicaIndexes = replicaIndexFilter{set: true, indexes: append([]int(nil), indexes...)}
	}
}

// KeepReplicas spares these replicas of the current release from stale cleanup until
// FinishSpread, so a node that stops serving them in the new plan keeps them until the commit.
func (c *Controller) KeepReplicas(indexes []int) {
	c.replicaIndexes.keep = append([]int(nil), indexes...)
}

// HookPending reports a post-deploy hook this pass deferred until the spread commits.
func (c *Controller) HookPending() bool { return c.hookPending }

// OweHook re-arms the deferred hook when an earlier pass deployed but could not commit.
func (c *Controller) OweHook() { c.hookPending = true }

// FinishSpread runs after the spread commit: it drops the replicas KeepReplicas spared and
// runs the post-deploy hook that finishReconcile deferred.
func (c *Controller) FinishSpread(ctx context.Context) error {
	if c.spreadDesired == nil {
		return nil
	}
	var errs []error
	if len(c.keptIdx) > 0 || c.gateOn {
		c.keptIdx = nil
		deployed := c.gateOn && c.cutoverDeployed
		if deployed {
			c.finishGatedCutover(ctx)
		}
		if err := c.retireStale(ctx, c.spreadTargets, c.spreadDesired, deployed); err != nil {
			errs = append(errs, fmt.Errorf("application/%s: trim moved replicas: %w", c.serviceName, err))
		}
	}
	if c.hookPending && len(c.spreadTargets) > 0 {
		c.hookPending = false
		if err := c.runPostDeployHookIfConfigured(ctx, c.spreadTargets, c.spreadDesired); err != nil {
			errs = append(errs, fmt.Errorf("application/%s: post-deploy hook: %w", c.serviceName, err))
		}
		if len(errs) == 0 && c.replicaIndexes.holdsPrimary() {
			c.promoteRelease(ctx, c.spreadDesired)
		}
	}
	if len(errs) == 0 {
		c.settleReleased(ctx)
	}
	return errors.Join(errs...)
}

func (f replicaIndexFilter) targets(replicas int, name func(int) string) []string {
	if !f.set {
		out := make([]string, replicas)
		for i := range out {
			out[i] = name(i)
		}
		return out
	}
	out := make([]string, 0, len(f.indexes))
	for _, i := range f.indexes {
		if i >= 0 && i < replicas {
			out = append(out, name(i))
		}
	}
	return out
}

// original maps a position in the filtered target list back to its replica index.
func (f replicaIndexFilter) original(pos int) int {
	if f.set && pos >= 0 && pos < len(f.indexes) {
		return f.indexes[pos]
	}
	return pos
}

// holdsPrimary reports whether this controller owns replica 0, which alone
// runs hooks and writes the rollout record.
func (f replicaIndexFilter) holdsPrimary() bool {
	if !f.set {
		return true
	}
	for _, i := range f.indexes {
		if i == 0 {
			return true
		}
	}
	return false
}

// cleanSpreadNode removes everything this service left on the controller's node.
func (c *Controller) cleanSpreadNode(ctx context.Context) (reconcile.Result, error) {
	if err := c.removeStale(ctx, nil); err != nil {
		return notReady("SpreadCleanupFailed", err), fmt.Errorf("application/%s: spread cleanup: %w", c.serviceName, err)
	}
	if err := c.removeWorkers(ctx, nil); err != nil {
		return notReady("SpreadCleanupFailed", err), fmt.Errorf("application/%s: spread cleanup: %w", c.serviceName, err)
	}
	if err := c.removeAllBrokerSidecars(ctx); err != nil {
		return notReady("SpreadCleanupFailed", err), fmt.Errorf("application/%s: spread cleanup: %w", c.serviceName, err)
	}
	if err := c.removeAllEgressSidecars(ctx); err != nil {
		return notReady("SpreadCleanupFailed", err), fmt.Errorf("application/%s: spread cleanup: %w", c.serviceName, err)
	}
	return ready("SpreadCleaned"), nil
}
