package ingress

import (
	"context"
	"log/slog"
	"os"
	"slices"

	"github.com/glincker/levelrail/internal/appkeys"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// KeyGateStore is optional on ServiceStore: domains that require an API key.
type KeyGateStore interface {
	ListDomainKeyGates(ctx context.Context) ([]store.DomainKeyGate, error)
}

var appKeyIdentityHeaders = []string{"X-Levelrail-Key-Id", "X-Levelrail-Key-Name"}

// appKeyGates maps every domain requiring a key to its check; a nil value marks
// a domain that cannot be checked and so must not be served.
func (c *Controller) appKeyGates(ctx context.Context) (map[string]*ingress.AuthGate, error) {
	ks, ok := c.store.(KeyGateStore)
	if !ok {
		return nil, nil
	}
	rows, err := ks.ListDomainKeyGates(ctx)
	if err != nil {
		return nil, err
	}
	timeout, err := ingress.CurrentAuthGateTimeout(ctx, os.Getenv)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: ignoring invalid auth gate timeout", slog.String("error", err.Error()))
	}
	gates := map[string]*ingress.AuthGate{}
	for _, row := range rows {
		if !row.Enabled {
			continue
		}
		gates[row.Domain] = nil
		header, err := appkeys.HeaderName(row.HeaderName)
		if err != nil || c.dashboardDial == "" || c.gateSecret == "" {
			c.logger.WarnContext(ctx, "ingress: API keys cannot be checked, domain left unrouted", slog.String("domain", row.Domain))
			continue
		}
		g := builtinAuthGate(store.DomainAuthGate{}, builtinGate{dial: c.dashboardDial, secret: c.gateSecret}, timeout)
		g.CopyHeaders = slices.Clone(appKeyIdentityHeaders)
		g.DropHeaders = []string{header}
		g.SetHeaders[ingress.GateHeaderMode] = ingress.GateModeAppKey
		if err := g.Validate(); err != nil {
			c.logger.WarnContext(ctx, "ingress: API key check invalid, domain left unrouted",
				slog.String("domain", row.Domain), slog.String("error", err.Error()))
			continue
		}
		gates[row.Domain] = g
	}
	return gates, nil
}

// splitKeyedHosts gives each keyed host its own route and drops hosts that
// cannot be checked.
func splitKeyedHosts[R any](routes []R, gates map[string]*ingress.AuthGate, hosts func(*R) *[]string, attach func(*R, *ingress.AuthGate)) []R {
	out := make([]R, 0, len(routes))
	for _, r := range routes {
		var rest []string
		for _, h := range *hosts(&r) {
			g, keyed := gates[h]
			switch {
			case !keyed:
				rest = append(rest, h)
			case g != nil:
				own := r
				*hosts(&own) = []string{h}
				attach(&own, g)
				out = append(out, own)
			}
		}
		if len(rest) > 0 {
			*hosts(&r) = rest
			out = append(out, r)
		}
	}
	return out
}

func attachAppKeys(routes []ingress.ProxyRoute, gates map[string]*ingress.AuthGate) []ingress.ProxyRoute {
	if len(gates) == 0 {
		return routes
	}
	return splitKeyedHosts(routes, gates,
		func(r *ingress.ProxyRoute) *[]string { return &r.Hosts },
		func(r *ingress.ProxyRoute, g *ingress.AuthGate) { r.AppKey = g })
}

func attachWakeAppKeys(wake []ingress.WakeRoute, gates map[string]*ingress.AuthGate) []ingress.WakeRoute {
	if len(gates) == 0 {
		return wake
	}
	return splitKeyedHosts(wake, gates,
		func(r *ingress.WakeRoute) *[]string { return &r.Hosts },
		func(r *ingress.WakeRoute, g *ingress.AuthGate) { r.AppKey = g })
}

// dropKeyedStatic removes keyed hosts from static routes, which cannot check a key.
func dropKeyedStatic(routes []ingress.StaticRoute, gates map[string]*ingress.AuthGate) []ingress.StaticRoute {
	if len(gates) == 0 {
		return routes
	}
	out := make([]ingress.StaticRoute, 0, len(routes))
	for _, r := range routes {
		r.Hosts = slices.DeleteFunc(slices.Clone(r.Hosts), func(h string) bool {
			_, keyed := gates[h]
			return keyed
		})
		if len(r.Hosts) > 0 {
			out = append(out, r)
		}
	}
	return out
}
