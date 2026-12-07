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

// applyAsleepCache lets a sleeping app's cached pages answer without a wake. Only
// hosts with caching on and no sign in, WAF, rate limit or abuse rule qualify;
// anything unreadable leaves the plain wake route.
func (c *Controller) applyAsleepCache(ctx context.Context, wake []ingress.WakeRoute, access asleepAccess, settings store.IngressSettings, certs []ingress.TLSCertificateOverride) []ingress.WakeRoute {
	// ref: 389287e1c146
	ps, ok := c.store.(TrafficPolicyStore)
	if !ok || len(wake) == 0 {
		return wake
	}
	rows, err := ps.ListDomainTrafficPolicies(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: sleeping apps serve no cached pages", slog.String("error", err.Error()))
		return wake
	}
	gated, guarded, err := c.accessGuarded(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: sleeping apps serve no cached pages", slog.String("error", err.Error()))
		return wake
	}
	policies := map[string]*trafficpolicy.Policy{}
	for _, row := range rows {
		p := policies[row.Domain]
		if p == nil {
			p = &trafficpolicy.Policy{}
			policies[row.Domain] = p
		}
		// A rule that cannot be read could be an access rule, so the host is left out.
		if err := p.Decode(row.Kind, row.Spec); err != nil {
			gated[row.Domain] = true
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
			_, basic := access.basicAuth[host]
			waf := access.waf[host]
			if p == nil || p.Cache == nil || !p.Cache.Enabled || basic || domainWAFConfig(waf) != nil || gated[host] || guarded[r.App] {
				plain = append(plain, host)
				continue
			}
			own := r
			own.Hosts, own.Hidden = []string{host}, access.hidden[host]
			own.CachePolicy = &ingress.RoutePolicy{
				Policy:                *p,
				TLSTerminatedUpstream: settings.TLSTerminatedUpstream,
				TLSReal:               settings.EffectiveACMEEnabled() || byoCert[host] || settings.TLSTerminatedUpstream,
				HTTPSPort:             settings.PublicHTTPSPort,
				GeoActive:             geoActive,
				Limits:                limits,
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

// accessGuarded returns the hosts behind a sign in gate and the apps with an active abuse rule.
func (c *Controller) accessGuarded(ctx context.Context) (hosts, apps map[string]bool, err error) {
	hosts, apps = map[string]bool{}, map[string]bool{}
	if gs, ok := c.store.(AuthGateStore); ok {
		rows, err := gs.ListDomainAuthGates(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, row := range rows {
			if row.Enabled {
				hosts[row.Domain] = true
			}
		}
	}
	if as, ok := c.store.(AbusePolicyStore); ok {
		rows, err := as.ListAppAbusePolicies(ctx)
		if err != nil {
			return nil, nil, err
		}
		limits := abuse.CurrentLimits(ctx)
		for _, row := range rows {
			var p abuse.Policy
			if json.Unmarshal(row.Spec, &p) != nil || p.Normalize(limits).Active() {
				apps[row.App] = true
			}
		}
	}
	return hosts, apps, nil
}
