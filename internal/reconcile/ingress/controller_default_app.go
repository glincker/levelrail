package ingress

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// defaultAppPlaceholder stands in for a default app that has no hostname of its
// own, so it still passes through the dial and per app control pipeline.
const defaultAppPlaceholder = "default-app.invalid"

// ipStateModeDefaultApp marks certificate state saved for the default app, not the dashboard.
const ipStateModeDefaultApp = "default_app"

// DefaultApp is the live default app configuration.
type DefaultApp struct {
	// Name resolves the app that receives unmatched requests, empty when off.
	Name func(context.Context) string
	// Forget clears a saved name whose app is gone, so a later app of the same
	// name never inherits the exposure.
	Forget func(ctx context.Context, name string)
}

// WithDefaultApp sends plain IP and unmatched host requests to one app.
func WithDefaultApp(d DefaultApp) Option {
	// ref: d4a2bd400b6a
	return func(c *Controller) { c.defaultApp = d }
}

// defaultAppPlan is one pass's decision about the default app.
type defaultAppPlan struct {
	name   string
	source *ingress.ProxyRoute
	reason string
}

func (c *Controller) defaultAppName(ctx context.Context) string {
	if c.defaultApp.Name == nil {
		return ""
	}
	return c.defaultApp.Name(ctx)
}

// planDefaultApp picks the route the default app is copied from, once every per
// domain control has been applied. It fails closed: any control that cannot be
// carried over leaves unmatched requests on the usual page.
func (c *Controller) planDefaultApp(ctx context.Context, name string, services []store.DesiredService, routes []ingress.ProxyRoute, claimed map[string]string, auth map[string]store.DomainBasicAuth, maintenance []ingress.MaintenanceRoute, redirects []ingress.RedirectRoute, wakes []ingress.WakeRoute) ([]ingress.ProxyRoute, defaultAppPlan) {
	plan := defaultAppPlan{name: name}
	if name == "" {
		return routes, plan
	}
	placeholder := map[string]ingress.ProxyRoute{}
	kept := make([]ingress.ProxyRoute, 0, len(routes))
	for _, r := range routes {
		if slices.Contains(r.Hosts, defaultAppPlaceholder) {
			placeholder[defaultAppPlaceholder] = r
			if r.Hosts = withoutHosts(r.Hosts, map[string]bool{defaultAppPlaceholder: true}); len(r.Hosts) == 0 {
				continue
			}
		}
		kept = append(kept, r)
	}
	i := slices.IndexFunc(services, func(s store.DesiredService) bool { return s.Name == name })
	if i < 0 || store.IsCanaryService(name) {
		if c.defaultApp.Forget != nil && i < 0 {
			c.defaultApp.Forget(ctx, name)
		}
		plan.reason = "there is no app named " + name
		return kept, plan
	}
	if !ingress.ServesHTTP(services[i]) {
		plan.reason = "the app serves no HTTP port"
		return kept, plan
	}
	if c.ipHosting != nil && c.ipHosting(ctx).Mode != runtimesettings.IPHostingOff {
		plan.reason = "ingress.ip_hosting serves the dashboard on the server address, which wins: set it to off to use a default app"
		return kept, plan
	}
	owned := func(hosts []string) bool {
		return slices.ContainsFunc(hosts, func(h string) bool { return claimed[h] == name })
	}
	for _, m := range maintenance {
		if owned(m.Hosts) {
			plan.reason = "the app is in maintenance mode"
			return kept, plan
		}
	}
	for _, w := range wakes {
		if owned(w.Hosts) {
			plan.reason = "the app is asleep"
			return kept, plan
		}
	}
	redirected := map[string]bool{}
	for _, r := range redirects {
		for _, h := range r.Hosts {
			redirected[h] = true
		}
	}
	var hosts []string
	for h, owner := range claimed {
		if owner == name && !redirected[h] {
			hosts = append(hosts, h)
		}
	}
	slices.Sort(hosts)
	byHost := map[string]ingress.ProxyRoute{}
	for _, r := range routes {
		for _, h := range r.Hosts {
			byHost[h] = r
		}
	}
	if r, ok := placeholder[defaultAppPlaceholder]; ok {
		byHost[defaultAppPlaceholder] = r
	}
	if len(hosts) == 0 {
		plan.reason = "the app has no running backend yet, or every domain of it redirects elsewhere"
		return kept, plan
	}
	var chosen *ingress.ProxyRoute
	chosenHost := ""
	for _, h := range hosts {
		r, ok := byHost[h]
		if !ok {
			plan.reason = "domain " + h + " of the app is not routed (no backend, or an access control that cannot be applied)"
			return kept, plan
		}
		r.Hosts = []string{h}
		switch {
		case chosen == nil:
		case !guarded(r):
			continue
		case !guarded(*chosen):
		case !c.sameControls(ctx, auth, chosenHost, *chosen, h, r):
			plan.reason = "domains " + chosenHost + " and " + h + " of the app have different access controls, so there is no single set to apply"
			return kept, plan
		default:
			continue
		}
		chosen, chosenHost = &r, h
	}
	if g := chosen.AuthGate; g != nil && g.SetHeaders != nil {
		plan.reason = "domain " + chosenHost + " uses the built-in sign-in gate, which only works on that domain"
		return kept, plan
	}
	plan.source = chosen
	return kept, plan
}

// guarded reports whether a route restricts who reaches the app.
func guarded(r ingress.ProxyRoute) bool {
	return r.BasicAuth != nil || r.AuthGate != nil || r.WAF != nil || r.Policy != nil || r.Maintenance != nil || len(r.SourceRanges) > 0
}

// sameControls compares two routes' restrictions. Basic auth hashes are salted,
// so the accounts are compared by user and resolved password.
func (c *Controller) sameControls(ctx context.Context, auth map[string]store.DomainBasicAuth, hostA string, a ingress.ProxyRoute, hostB string, b ingress.ProxyRoute) bool {
	if (a.BasicAuth == nil) != (b.BasicAuth == nil) {
		return false
	}
	if a.BasicAuth != nil {
		if auth[hostA].Username != auth[hostB].Username || c.basicAuthSecrets == nil {
			return false
		}
		pa, errA := c.basicAuthSecrets.Resolve(ctx, store.DomainBasicAuthSecretsKey(hostA), store.DomainBasicAuthPasswordEnvKey)
		pb, errB := c.basicAuthSecrets.Resolve(ctx, store.DomainBasicAuthSecretsKey(hostB), store.DomainBasicAuthPasswordEnvKey)
		if errA != nil || errB != nil || pa != pb {
			return false
		}
	}
	return reflect.DeepEqual(a.AuthGate, b.AuthGate) && reflect.DeepEqual(a.WAF, b.WAF) &&
		reflect.DeepEqual(a.Policy, b.Policy) && reflect.DeepEqual(a.Maintenance, b.Maintenance) &&
		slices.Equal(a.SourceRanges, b.SourceRanges)
}

// defaultRoute builds the catch all, excluding every hostname this server knows
// about whether or not it is routed this pass.
func defaultRoute(plan defaultAppPlan, known, ownIPs []string) *ingress.DefaultRoute {
	if plan.source == nil {
		return nil
	}
	skip := map[string]bool{"": true, defaultAppPlaceholder: true}
	for _, ip := range ownIPs {
		skip[ip] = true
	}
	var exclude []string
	for _, h := range known {
		h = strings.ToLower(strings.TrimSpace(h))
		if !skip[h] {
			skip[h] = true
			exclude = append(exclude, h)
		}
	}
	slices.Sort(exclude)
	return &ingress.DefaultRoute{Route: *plan.source, ExcludeHosts: exclude}
}

// knownHosts lists every hostname configured anywhere on this server.
func (c *Controller) knownHosts(ctx context.Context, claimed map[string]string, services []store.DesiredService, sets map[string]map[string][]string, sites []store.StaticSite, fallback ingress.FallbackResolver, extra ...string) ([]string, error) {
	known := append([]string{}, extra...)
	for h := range claimed {
		known = append(known, h)
	}
	addFallback := func(name string) {
		if h, ok := fallback.Domain(name); ok {
			known = append(known, h)
		}
	}
	for _, s := range services {
		known = append(known, routedDomains(s, sets)...)
		addFallback(s.Name)
	}
	for _, s := range sites {
		known = append(known, s.Domains...)
		addFallback(s.Name)
	}
	if src, ok := c.store.(StandaloneDomainStore); ok {
		rows, err := src.ListStandaloneDomains(ctx)
		if err != nil {
			return nil, err
		}
		for _, d := range rows {
			known = append(known, d.Domain)
		}
	}
	if src, ok := c.store.(interface {
		GetDashboardURL(context.Context) (string, error)
	}); ok {
		raw, err := src.GetDashboardURL(ctx)
		if err != nil {
			return nil, err
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" && net.ParseIP(u.Hostname()) == nil {
			known = append(known, u.Hostname())
		}
	}
	return known, nil
}

// recordDefaultApp publishes what an applied pass did, for the API to verify against.
func (c *Controller) recordDefaultApp(ctx context.Context, plan defaultAppPlan, cfg *ingress.Config, ips *ingress.IPHosting) {
	st := ingress.DefaultAppState{App: plan.name, Reason: plan.reason}
	st.HTTP, st.HTTPS = cfg.DefaultListeners()
	st.Routed = st.HTTP || st.HTTPS
	switch {
	case st.Routed && ips != nil:
		st.Addresses = append(append([]string{}, ips.PublicIPs...), ips.LANIPs...)
	case !st.Routed && plan.source != nil:
		st.Reason = "no listener can serve unmatched requests: there is no TLS listener, and plain HTTP redirects or is not served"
	}
	if st.App != "" && !st.Routed {
		c.logger.WarnContext(ctx, "ingress: default app is not routed", slog.String("app", st.App), slog.String("reason", st.Reason))
	}
	ingress.SetDefaultAppState(st)
}
