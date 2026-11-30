package application

import (
	"context"
	"slices"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/store"
)

// SpreadCutoverState holds, per service, a release change that deployed on some node but is not
// yet proven on every node, so it survives the per-pass controller rebuild.
type SpreadCutoverState = SpreadHookState

// NewSpreadCutoverState returns an empty state to share between passes.
func NewSpreadCutoverState() *SpreadCutoverState { return NewSpreadHookState() }

// cutoverHolder is the optional gate contract of a sub: it holds the old release until the wrapper
// has seen every node ready, then retires it, or removes its new replicas when a node fails.
type cutoverHolder interface {
	CutoverPending(ctx context.Context) bool
	MarkCutover()
	AbortCutover(ctx context.Context) error
}

// spreadGateApplies reports whether this node's sub holds its old release until the wrapper cuts over.
// Recreate stops everything up front and a pinned host port cannot run two releases, so neither can wait.
func (c *Controller) spreadGateApplies(desired *store.DesiredService, strategy string) bool {
	return c.capturing && c.replicaIndexes.set && len(c.replicaIndexes.indexes) > 0 &&
		desired.HostPort == nil && strategy != strategyRecreate
}

// MarkCutover tells the sub a release change deployed somewhere, so the retire step opens a drain window.
func (c *Controller) MarkCutover() { c.cutoverDeployed = true }

// CutoverPending reports whether this node deployed the new release this pass while the old one still runs.
func (c *Controller) CutoverPending(ctx context.Context) bool {
	if !c.gateOn || !c.cutoverDeployed || len(c.spreadTargets) == 0 {
		return false
	}
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return false
	}
	current := releaseOf(c.spreadTargets[0])
	for _, cs := range c.filterStale(all, c.spreadTargets) {
		if cs.Running && releaseOf(cs.Name) != current {
			return true
		}
	}
	return false
}

// AbortCutover removes this node's new replicas so only the old release serves after a failed rollout.
func (c *Controller) AbortCutover(ctx context.Context) error {
	if !c.gateOn || len(c.spreadTargets) == 0 {
		return nil
	}
	ctx = c.fenced(ctx)
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return err
	}
	mine := all[:0:0]
	for _, cs := range all {
		if slices.Contains(c.spreadTargets, cs.Name) && ownsContainer(c.serviceName, cs.Name) && c.ownsInstance(cs) {
			mine = append(mine, cs)
		}
	}
	return c.removeContainers(ctx, mine)
}

// finishGatedCutover is the deferred half of finishReconcile for a gated node: the gate record and pin.
func (c *Controller) finishGatedCutover(ctx context.Context) {
	desired, targets := c.spreadDesired, c.spreadTargets
	if desired == nil || len(targets) == 0 {
		return
	}
	if c.replicaIndexes.holdsPrimary() {
		c.recordGate(ctx, desired, targets[0], deploysafety.PhaseCutover, deploysafety.StatusPassed, "",
			"traffic moved to every node's ready replicas")
	}
	c.pinServing(ctx, desired)
}
