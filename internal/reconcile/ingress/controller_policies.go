package ingress

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// TrafficPolicyStore is optional on ServiceStore: a store without it (most
// test fakes) simply routes every domain with default behavior.
type TrafficPolicyStore interface {
	ListDomainTrafficPolicies(ctx context.Context) ([]store.DomainTrafficPolicy, error)
}

const (
	targetCacheTTL     = time.Minute
	targetResolveLimit = 3 * time.Second
)

// targetCache keeps checked external forwarder addresses for a minute so a
// burst of reconcile passes does not re-resolve DNS every time, while a
// record changed to a private address is still caught within a minute.
type targetCache struct {
	mu      sync.Mutex
	entries map[targetKey]cachedTarget
}

// targetKey carries the guard's rules: an answer given under one guard says
// nothing about a stricter one.
type targetKey struct {
	url                         string
	allowPrivate, allowLoopback bool
	own                         string
}

func newTargetKey(guard trafficpolicy.EgressGuard, rawURL string) targetKey {
	own := slices.Clone(guard.Own)
	slices.SortFunc(own, netip.Addr.Compare)
	return targetKey{
		url: rawURL, allowPrivate: guard.AllowPrivate, allowLoopback: guard.AllowLoopback,
		own: fmt.Sprint(slices.Compact(own)),
	}
}

type cachedTarget struct {
	target  trafficpolicy.ResolvedTarget
	err     error
	expires time.Time
}

func (tc *targetCache) resolve(ctx context.Context, guard trafficpolicy.EgressGuard, resolver trafficpolicy.Resolver, rawURL string, now time.Time) (trafficpolicy.ResolvedTarget, error) {
	key := newTargetKey(guard, rawURL)
	tc.mu.Lock()
	if e, ok := tc.entries[key]; ok && now.Before(e.expires) {
		tc.mu.Unlock()
		return e.target, e.err
	}
	tc.mu.Unlock()
	rctx, cancel := context.WithTimeout(ctx, targetResolveLimit)
	defer cancel()
	t, err := guard.CheckTarget(rctx, resolver, rawURL)
	tc.mu.Lock()
	if tc.entries == nil {
		tc.entries = map[targetKey]cachedTarget{}
	}
	// A changed guard leaves its old keys behind, so drop what expired.
	maps.DeleteFunc(tc.entries, func(_ targetKey, e cachedTarget) bool { return !now.Before(e.expires) })
	tc.entries[key] = cachedTarget{target: t, err: err, expires: now.Add(targetCacheTTL)}
	tc.mu.Unlock()
	return t, err
}

// applyTrafficPolicies attaches each domain's stored traffic controls to its
// proxy route. Rows that fail to decode are skipped with a warning rather
// than failing the whole pass for every other domain.
func (c *Controller) applyTrafficPolicies(ctx context.Context, routes []ingress.ProxyRoute, claimedHosts map[string]string, settings store.IngressSettings, certs []ingress.TLSCertificateOverride, sleeping map[string]bool, gated map[string]store.AppLoginGate, login loginHosts) ([]ingress.ProxyRoute, error) {
	ingress.SetHTTPRedirectActive(c.httpRedirect && !settings.TLSTerminatedUpstream)
	ps, ok := c.store.(TrafficPolicyStore)
	if !ok {
		return routes, nil
	}
	rows, err := ps.ListDomainTrafficPolicies(ctx)
	if err != nil {
		return routes, err
	}
	if len(rows) == 0 {
		return routes, nil
	}
	policies := map[string]*trafficpolicy.Policy{}
	for _, row := range rows {
		p := policies[row.Domain]
		if p == nil {
			p = &trafficpolicy.Policy{}
			policies[row.Domain] = p
		}
		if err := p.Decode(row.Kind, row.Spec); err != nil {
			c.logger.WarnContext(ctx, "ingress: skipping undecodable domain traffic policy",
				slog.String("domain", row.Domain), slog.String("kind", row.Kind), slog.String("error", err.Error()))
		}
	}

	owners, err := c.forwardOwners(ctx, policies)
	if err != nil {
		return routes, err
	}

	appDials := map[string]string{}
	for _, r := range routes {
		if len(r.Hosts) == 0 || r.BackendDial == "" {
			continue
		}
		if owner := claimedHosts[r.Hosts[0]]; owner != "" {
			if _, seen := appDials[owner]; !seen {
				appDials[owner] = r.BackendDial
			}
		}
	}
	appWake := make(map[string]ingress.WakeRoute, len(sleeping))
	for name := range sleeping {
		appWake[name] = c.wakeRoute(name, nil)
	}
	byoCert := map[string]bool{}
	for _, cert := range certs {
		byoCert[cert.Host] = true
	}
	limits := trafficpolicy.LimitsFromEnv(os.Getenv)
	guard := trafficpolicy.EgressGuardFromEnv(os.Getenv, c.ownHosts(ctx)...)
	geoActive := ingress.DefaultGeoResolver().Status().Active
	now := time.Now()

	routes = splitPolicyHosts(routes, policies)
	for i := range routes {
		if len(routes[i].Hosts) == 0 {
			continue
		}
		host := routes[i].Hosts[0]
		p, ok := policies[host]
		if !ok || p.Empty() {
			continue
		}
		rp := &ingress.RoutePolicy{
			Policy:                *p,
			AppDials:              forwardDials(appDials, owners, gated, claimedHosts[host], login[host]),
			AppWake:               forwardDials(appWake, owners, gated, claimedHosts[host], login[host]),
			Targets:               map[string]trafficpolicy.ResolvedTarget{},
			TLSTerminatedUpstream: settings.TLSTerminatedUpstream,
			TLSReal:               settings.EffectiveACMEEnabled() || byoCert[host] || settings.TLSTerminatedUpstream,
			HTTPSPort:             settings.PublicHTTPSPort,
			GeoActive:             geoActive,
			Limits:                limits,
		}
		if p.Forwarders != nil {
			var refused []string
			for _, f := range p.Forwarders.Rules {
				if f.Action == trafficpolicy.ActionApp && !sameProject(owners, claimedHosts[host], f.App) {
					c.logger.WarnContext(ctx, "ingress: path rule to an app outside the domain's project refused, the rule answers 502",
						slog.String("domain", host), slog.String("app", f.App))
					refused = append(refused, fmt.Sprintf("path %s goes to app %s, which is not in this domain's project, so it answers 502", f.Match.Path, f.App))
				}
				if f.Action != trafficpolicy.ActionURL {
					continue
				}
				t, err := c.policyTargets.resolve(ctx, guard, net.DefaultResolver, f.URL, now)
				if err != nil {
					c.logger.WarnContext(ctx, "ingress: forwarder target refused, the rule answers 502",
						slog.String("domain", host), slog.String("url", f.URL), slog.String("error", err.Error()))
					continue
				}
				rp.Targets[f.URL] = t
			}
			if len(refused) > 0 {
				c.issues.note(host, store.DomainCondPathRuleRefused, store.DomainConditionDegraded, strings.Join(refused, "; "))
			}
		}
		routes[i].Policy = rp
	}
	return routes, nil
}

// serverAddressStore is implemented by stores that keep a saved server address.
type serverAddressStore interface {
	GetServerAddressOverride(ctx context.Context) (store.ServerAddressOverride, error)
}

// ownHosts are the advertised addresses of this server, which a container's
// interfaces do not show.
func (c *Controller) ownHosts(ctx context.Context) []string {
	hosts := []string{c.publicHost}
	if st, ok := c.store.(serverAddressStore); ok {
		o, err := st.GetServerAddressOverride(ctx)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: read server address override", slog.String("error", err.Error()))
			return hosts
		}
		hosts = append(hosts, o.IPv4, o.IPv6)
	}
	return hosts
}

// appOwners is implemented by stores that know every app's team and project.
type appOwners interface {
	OwnersOfApps(ctx context.Context) (map[string]*store.ResourceOwner, error)
}

// forwardOwners loads app ownership when a path rule names an app. Without it
// no rule may leave the domain's own app.
func (c *Controller) forwardOwners(ctx context.Context, policies map[string]*trafficpolicy.Policy) (map[string]*store.ResourceOwner, error) {
	src, ok := c.store.(appOwners)
	if !ok {
		return nil, nil
	}
	for _, p := range policies {
		if p.Forwarders == nil {
			continue
		}
		for _, f := range p.Forwarders.Rules {
			if f.Action == trafficpolicy.ActionApp {
				return src.OwnersOfApps(ctx)
			}
		}
	}
	return nil, nil
}

// sameProject is false when either app's owner is unknown.
func sameProject(owners map[string]*store.ResourceOwner, a, b string) bool {
	if a == b {
		return true
	}
	x, y := owners[a], owners[b]
	return x != nil && y != nil && *x == *y
}

// splitPolicyHosts gives every host with a policy its own route: routes
// group plain hosts together, and a policy must never spill onto a sibling.
func splitPolicyHosts(routes []ingress.ProxyRoute, policies map[string]*trafficpolicy.Policy) []ingress.ProxyRoute {
	out := make([]ingress.ProxyRoute, 0, len(routes))
	for _, r := range routes {
		if len(r.Hosts) < 2 {
			out = append(out, r)
			continue
		}
		var rest []string
		for _, h := range r.Hosts {
			if p, ok := policies[h]; ok && !p.Empty() {
				own := r
				own.Hosts = []string{h}
				out = append(out, own)
				continue
			}
			rest = append(rest, h)
		}
		if len(rest) > 0 {
			r.Hosts = rest
			out = append(out, r)
		}
	}
	return out
}
