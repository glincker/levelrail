package api

import (
	"context"

	"github.com/glincker/levelrail/internal/ingress"
)

// applyAccessChange makes a restriction change effective before the API
// answers: cached pages are dropped at once, then the edge config is applied.
// It returns "live" once the edge applied it, "pending" otherwise.
func (rt *Router) applyAccessChange(ctx context.Context, domains ...string) string {
	// ref: e916b6a55587
	purgeHostCache(domains)
	if rt.reconcileNudger == nil {
		return "pending"
	}
	mark := ingress.PassMark()
	rt.nudgeReconciler()
	// Bounded by the same edge apply wait a static publish uses.
	state := rt.waitStaticServing(ctx, mark)
	// A page fetched under the old rules may have been stored meanwhile.
	purgeHostCache(domains)
	return state
}

func purgeHostCache(domains []string) {
	for _, d := range domains {
		ingress.DefaultResponseCache().Purge(d, ingress.PurgeAll, "")
	}
}

// appHosts is the app's configured domains, empty when it cannot be read.
func (rt *Router) appHosts(ctx context.Context, app string) []string {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return nil
	}
	return svc.Domains
}
