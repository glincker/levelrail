package ingress

import (
	"context"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/staticroutes"
	"github.com/glincker/levelrail/internal/store"
)

// staticCandidateStore is optional on ServiceStore: a store without it has no version of a site on trial.
type staticCandidateStore interface {
	ListDeployCandidates(ctx context.Context) ([]store.DeployCandidate, error)
}

// staticCandidateRoutes serves each static site version on trial on its own host, always behind the
// sign-in. A host whose gate cannot be built, or that is already taken, is left unrouted.
func (c *Controller) staticCandidateRoutes(ctx context.Context, claimed map[string]string) []ingress.StaticRoute {
	// ref: 0f4564bac532
	cs, ok := c.store.(staticCandidateStore)
	if !ok {
		return nil
	}
	list, err := cs.ListDeployCandidates(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list versions on trial failed, static ones are not routed", slog.String("error", err.Error()))
		return nil
	}
	login := loginHosts{}
	var serve []store.DeployCandidate
	for _, d := range list {
		if d.StaticDir == "" || d.Host == "" || d.Status != store.DeployCandidateRunning {
			continue
		}
		if owner, taken := claimed[d.Host]; taken {
			c.logger.WarnContext(ctx, "ingress: address of a version on trial is already routed, skipping",
				slog.String("app", d.AppName), slog.String("already_routed_to", owner))
			continue
		}
		claimed[d.Host] = d.ServiceName
		login[d.Host] = true
		serve = append(serve, d)
	}
	if len(serve) == 0 {
		return nil
	}
	gates := map[string]*ingress.AuthGate{}
	addLoginGates(ctx, c.logger, gates, login, os.Getenv, builtinGate{dial: c.dashboardDial, secret: c.gateSecret})
	var routes []ingress.StaticRoute
	for _, d := range serve {
		gate := gates[d.Host]
		if gate == nil {
			continue
		}
		rules, err := staticroutes.LoadSidecar(d.StaticDir)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: routing rules of a version on trial are unreadable, serving files without them",
				slog.String("app", d.AppName), slog.String("error", err.Error()))
		}
		routes = append(routes, ingress.StaticRoute{Hosts: []string{d.Host}, RootDir: d.StaticDir, Rules: rules.WithoutProxy(), AuthGate: gate})
	}
	return routes
}
