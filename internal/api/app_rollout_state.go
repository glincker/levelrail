package api

import (
	"context"
	"slices"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const rolloutUpdating = "updating"

// applyRolloutStates runs the check over a whole list page under one deadline, so
// slow nodes cost the request one timeout and not one per app.
func (rt *Router) applyRolloutStates(ctx context.Context, out []appListResource, svcs []store.DesiredService, conditions map[string][]reconcile.Condition) {
	ctx, cancel := context.WithTimeout(ctx, rt.tunableDuration(ctx, runtimesettings.KeyAppsSummaryTimeout, envAppsSummaryTimeout, defaultAppsSummaryTimeout))
	defer cancel()
	for i := range out {
		if ctx.Err() != nil {
			return
		}
		rt.applyRolloutState(ctx, out[i].Summary, svcs[i], conditions[applicationControllerName(svcs[i].Name)])
	}
}

// applyRolloutState keeps an app ready while the previous release still serves
// and the new one is inside its readiness window. Read only.
func (rt *Router) applyRolloutState(ctx context.Context, s *appListSummary, svc store.DesiredService, conditions []reconcile.Condition) {
	// ref: e9b9455bc3d7
	if s == nil || s.Ready != "false" || svc.Suspended || !readinessPending(conditions) || !rt.previousReleaseServing(ctx, svc) {
		return
	}
	s.Ready = "true"
	s.Rollout = rolloutUpdating
}

// previousReleaseServing reports a running, not unhealthy container of this app
// that is not part of the release being rolled out.
func (rt *Router) previousReleaseServing(ctx context.Context, svc store.DesiredService) bool {
	if rt.execRuntime == nil {
		return false
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, rt.tunableDuration(ctx, runtimesettings.KeyAppsSummaryTimeout, envAppsSummaryTimeout, defaultAppsSummaryTimeout))
	defer cancel()
	containers, err := runtime.ListByPrefix(ctx, svc.Name+"-")
	if err != nil {
		return false
	}
	next := desiredServiceContainerNames(svc)
	return slices.ContainsFunc(containers, func(c docker.ContainerState) bool {
		return c.Running && !c.Paused && (c.Health == "" || c.Health == "healthy") &&
			application.OwnsContainer(svc.Name, c.Name) && !slices.Contains(next, c.Name)
	})
}
