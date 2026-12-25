package ingress

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

// gatedBackends collects every local address that serves a login gated app, canary clone included.
func (c *Controller) gatedBackends(ctx context.Context, gated map[string]store.AppLoginGate, services map[string]*store.DesiredService) (*standalone.Backends, error) {
	// ref: 5307da06498d
	b := standalone.NewBackends(append([]string{c.publicHost}, c.previousHosts...))
	for app := range gated {
		for _, name := range []string{app, store.CanaryServiceName(app)} {
			containers, err := c.listLocal(ctx, name+"-")
			if err != nil {
				return nil, fmt.Errorf("list containers of %s: %w", name, err)
			}
			for _, cs := range containers {
				if application.OwnsContainer(name, cs.Name) {
					b.Add(cs)
				}
			}
			if svc, ok := services[name]; ok && c.hostNetworkOn(ctx) {
				b.AddHostPort(svc.Port)
			}
		}
	}
	return b, nil
}

// reachesGatedApp reports whether a standalone target, resolved to dial, lands on a login gated app.
func reachesGatedApp(t standalone.Target, dial string, gated map[string]store.AppLoginGate, backends *standalone.Backends) bool {
	switch t.Kind {
	case standalone.KindApp:
		_, ok := gated[strings.TrimSuffix(t.App, store.CanaryServiceSuffix)]
		return ok
	case standalone.KindContainer:
		for app := range gated {
			if application.OwnsContainer(app, t.Container) || application.OwnsContainer(store.CanaryServiceName(app), t.Container) {
				return true
			}
		}
	}
	return backends.Reaches(dial)
}

// forwardDials drops apps of another project and login gated apps from a host's
// forwarder targets. Only a gated app's own host behind its sign-in may still forward to it.
func forwardDials[V any](all map[string]V, owners map[string]*store.ResourceOwner, gated map[string]store.AppLoginGate, owner string, behindGate bool) map[string]V {
	out := make(map[string]V, len(all))
	for app, v := range all {
		if !sameProject(owners, owner, app) {
			continue
		}
		if _, ok := gated[app]; !ok || (app == owner && behindGate) {
			out[app] = v
		}
	}
	return out
}
