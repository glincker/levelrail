package api

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// applyResourcesLive pushes resources onto containerName's currently
// running container via the Engine API's live ContainerUpdate, instead
// of waiting for a recreate. Best effort: nodeID not reachable, or the
// container not currently running, both return false with no error
// surfaced to the caller. The existing recreate-on-next-deploy-or-
// restart path still converges resources correctly regardless, so this
// is purely a fast path, never the only way resources take effect.
func (rt *Router) applyResourcesLive(ctx context.Context, nodeID, containerName string, resources *store.ServiceResources) bool {
	applied, _ := rt.updateResourcesLive(ctx, nodeID, containerName, resources)
	return applied
}

// updateResourcesLive is applyResourcesLive that also says whether the container was found running.
func (rt *Router) updateResourcesLive(ctx context.Context, nodeID, containerName string, resources *store.ServiceResources) (applied, running bool) {
	if rt.execRuntime == nil {
		return false, false
	}
	runtime, err := rt.execRuntime(nodeID)
	if err != nil {
		return false, false
	}
	inspectCtx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	state, err := runtime.InspectByName(inspectCtx, containerName)
	cancel()
	if err != nil || state == nil || !state.Running {
		return false, false
	}
	var toApply docker.Resources
	if resources != nil {
		toApply = docker.Resources{
			MemoryBytes:     resources.MemoryBytes,
			NanoCPUs:        resources.NanoCPUs,
			SwapMemoryBytes: resources.SwapMemoryBytes,
			CPUSetCPUs:      resources.CPUSetCPUs,
		}
	}
	return runtime.UpdateResources(ctx, state.ID, toApply) == nil, true
}

// applyResourcesLiveToReplicas is applyResourcesLive generalized to
// every replica target desired.Replicas describes (desiredServiceContainerNames,
// system_prune.go), for a multi-replica app. Returns true if it applied
// live to at least one running replica; a partially-converged app (some
// replicas updated, others not yet running) still reports true, since
// every replica that is running now has the right limits, and any
// replica not yet running will get them at create time regardless.
func (rt *Router) applyResourcesLiveToReplicas(ctx context.Context, desired store.DesiredService) bool {
	return rt.applyResourcesLiveCounted(ctx, desired).Applied > 0
}

// liveApplyCount says how many of an app's replicas run now and how many took a live update.
type liveApplyCount struct{ Applied, Running, Replicas int }

// applyResourcesLiveCounted updates every replica on the node it runs on and counts the outcome.
func (rt *Router) applyResourcesLiveCounted(ctx context.Context, desired store.DesiredService) liveApplyCount {
	names := desiredServiceContainerNames(desired)
	out := liveApplyCount{Replicas: len(names)}
	for i, name := range names {
		applied, running := rt.updateResourcesLive(ctx, helperNodeID(&desired, i), name, desired.Resources)
		if running {
			out.Running++
		}
		if applied {
			out.Applied++
		}
	}
	return out
}
