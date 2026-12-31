package application

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// RequestHolder pauses an app's requests at the edge while no release runs.
type RequestHolder interface {
	// Begin is called just before the serving release stops.
	Begin(ctx context.Context, app string)
	// Stopped is called once the stop finished or failed.
	Stopped(app string)
}

// WithRequestHolder wires the edge pause; unset, visitors see the unavailable page.
func WithRequestHolder(h RequestHolder) Option {
	return func(ctrl *Controller) { ctrl.requestHolder = h }
}

// holdRequests pauses the app's requests and returns the call that marks the
// stop done. A release spread over nodes keeps serving elsewhere, so it is never paused.
func (c *Controller) holdRequests(ctx context.Context) func() {
	if c.requestHolder == nil || c.replicaIndexes.set || store.IsCanaryService(c.serviceName) {
		return func() {}
	}
	c.requestHolder.Begin(ctx, c.serviceName)
	return func() { c.requestHolder.Stopped(c.serviceName) }
}

// MayStopFirst reports whether a deploy of desired can stop the old release
// before the next one starts.
func MayStopFirst(desired *store.DesiredService) bool {
	if desired.Strategy == strategyRecreate {
		return true
	}
	if desired.Replicas > 1 {
		return false
	}
	if len(pinnedHostPorts(desired)) > 0 || desired.Runtime.HasStaticAddress() {
		return true
	}
	if desired.Runtime != nil && desired.Runtime.VolumeOverlap != nil && *desired.Runtime.VolumeOverlap {
		return false
	}
	return writableData(desired)
}

func anyRunning(containers []docker.ContainerState) bool {
	for i := range containers {
		if containers[i].Running {
			return true
		}
	}
	return false
}
