package ingress

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/abuse"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// asleepAccess is the per host access config this pass already loaded.
type asleepAccess struct {
	basicAuth map[string]store.DomainBasicAuth
	waf       map[string]store.DomainWAF
	hidden    map[string]bool
}

// guardedWakeRoutes gives each sleeping host the basic auth and WAF its awake
// route has, so an anonymous request is refused before it can wake the app. A
// host whose password cannot be resolved is left unrouted: fail closed.
func (c *Controller) guardedWakeRoutes(ctx context.Context, app string, hosts []string, auth map[string]store.DomainBasicAuth, waf map[string]store.DomainWAF, hidden map[string]bool) []ingress.WakeRoute {
	return c.wakeRoutesFrom(app, c.routesForService(ctx, hosts, c.wakeDial, auth, waf, nil, hidden))
}

// wakeRoutesFrom reuses already resolved guards, so one pass cannot resolve a secret twice and differ.
func (c *Controller) wakeRoutesFrom(app string, routes []ingress.ProxyRoute) []ingress.WakeRoute {
	var out []ingress.WakeRoute
	for _, pr := range routes {
		r := c.wakeRoute(app, pr.Hosts)
		r.BasicAuth, r.WAF, r.Hidden = pr.BasicAuth, pr.WAF, pr.Hidden
		out = append(out, r)
	}
	return out
}

// applyAuthGatesToWake puts each enabled auth gate in front of its wake route,
// on its own route; a gate that no longer validates drops the host.
func (c *Controller) applyAuthGatesToWake(ctx context.Context, wake []ingress.WakeRoute) ([]ingress.WakeRoute, error) {
	gs, ok := c.store.(AuthGateStore)
	if !ok || len(wake) == 0 {
		return wake, nil
	}
	rows, err := gs.ListDomainAuthGates(ctx)
	if err != nil {
		return wake, err
	}
	gates := authGatesByDomain(ctx, c.logger, rows, os.Getenv, builtinGate{dial: c.dashboardDial, secret: c.gateSecret})
	out := make([]ingress.WakeRoute, 0, len(wake))
	for _, r := range wake {
		var rest []string
		for _, h := range r.Hosts {
			g, gated := gates[h]
			switch {
			case !gated:
				rest = append(rest, h)
			case g != nil:
				own := r
				own.Hosts, own.AuthGate = []string{h}, g
				out = append(out, own)
			}
		}
		if len(rest) > 0 {
			r.Hosts = rest
			out = append(out, r)
		}
	}
	return out, nil
}

// applyAsleepPolicies adds the abuse defense and front traffic rules to wake
// routes, and lets cached pages answer without a wake only on hosts with caching
// on and no sign in, WAF, rate limit or abuse rule. Anything unreadable leaves no cache.
func (c *Controller) applyAsleepPolicies(ctx context.Context, wake []ingress.WakeRoute, access asleepAccess, settings store.IngressSettings, certs []ingress.TLSCertificateOverride) []ingress.WakeRoute {
	// ref: 389287e1c146
	if len(wake) == 0 {
		return wake
	}
	abusive, guarded, abuseErr := c.asleepAbuse(ctx)
	for i := range wake {
		if p, ok := abusive[wake[i].App]; ok {
			wake[i].Abuse = &ingress.AbusePolicy{App: wake[i].App, Policy: p}
		}
	}
	ps, ok := c.store.(TrafficPolicyStore)
	if !ok {
		return wake
	}
	rows, err := ps.ListDomainTrafficPolicies(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: sleeping apps serve no cached pages", slog.String("error", err.Error()))
		return wake
	}
	policies := map[string]*trafficpolicy.Policy{}
	unreadable := map[string]bool{}
	for _, row := range rows {
		p := policies[row.Domain]
		if p == nil {
			p = &trafficpolicy.Policy{}
			policies[row.Domain] = p
		}
		// A rule that cannot be read could be an access rule, so the host gets no cache.
		if err := p.Decode(row.Kind, row.Spec); err != nil {
			unreadable[row.Domain] = true
		}
	}
	byoCert := map[string]bool{}
	for _, cert := range certs {
		byoCert[cert.Host] = true
	}
	limits := trafficpolicy.LimitsFromEnv(os.Getenv)
	geoActive := ingress.DefaultGeoResolver().Status().Active

	out := make([]ingress.WakeRoute, 0, len(wake))
	for _, r := range wake {
		var plain []string
		for _, host := range r.Hosts {
			p := policies[host]
			if p == nil {
				plain = append(plain, host)
				continue
			}
			own := r
			own.Hosts, own.Hidden = []string{host}, r.Hidden || access.hidden[host]
			rp := &ingress.RoutePolicy{
				Policy:                *p,
				TLSTerminatedUpstream: settings.TLSTerminatedUpstream,
				TLSReal:               settings.EffectiveACMEEnabled() || byoCert[host] || settings.TLSTerminatedUpstream,
				HTTPSPort:             settings.PublicHTTPSPort,
				GeoActive:             geoActive,
				Limits:                limits,
			}
			_, basic := access.basicAuth[host]
			open := !basic && domainWAFConfig(access.waf[host]) == nil && r.AuthGate == nil && !guarded[r.App] && abuseErr == nil && !unreadable[host]
			if open && p.Cache != nil && p.Cache.Enabled {
				own.CachePolicy = rp
			} else {
				own.FrontPolicy = rp
			}
			out = append(out, own)
		}
		if len(plain) > 0 {
			r.Hosts = plain
			out = append(out, r)
		}
	}
	return out
}

// asleepAbuse returns the enforceable abuse policy per app, and the apps whose
// pages must not come from the cache because of one.
func (c *Controller) asleepAbuse(ctx context.Context) (policies map[string]abuse.Policy, guarded map[string]bool, err error) {
	policies, guarded = map[string]abuse.Policy{}, map[string]bool{}
	as, ok := c.store.(AbusePolicyStore)
	if !ok {
		return policies, guarded, nil
	}
	rows, err := as.ListAppAbusePolicies(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: abuse policies unavailable for sleeping apps", slog.String("error", err.Error()))
		return policies, guarded, err
	}
	limits := abuse.CurrentLimits(ctx)
	for _, row := range rows {
		var p abuse.Policy
		if json.Unmarshal(row.Spec, &p) != nil {
			guarded[row.App] = true
			continue
		}
		p = p.Normalize(limits)
		if !p.Active() {
			continue
		}
		guarded[row.App] = true
		if p.Validate(limits) == nil {
			policies[row.App] = p
		}
	}
	return policies, guarded, nil
}
