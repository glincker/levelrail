package ingress

import (
	"context"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// previousDashboardReader is optional on ServiceStore.
type previousDashboardReader interface {
	PreviousDashboardHosts(ctx context.Context) ([]string, error)
}

// previousDashboardRoutes keeps the dashboard on hosts it moved away from until the operator is on the new one.
// They rank last: a host any app, site or standalone domain names is never served, even while that one is down.
func (c *Controller) previousDashboardRoutes(ctx context.Context, claimed map[string]string, services []store.DesiredService, sites []store.StaticSite, plan standalonePlan) ([]ingress.ProxyRoute, []string, error) {
	st, ok := c.store.(previousDashboardReader)
	if !ok || c.dashboardDial == "" {
		return nil, nil, nil
	}
	previous, err := st.PreviousDashboardHosts(ctx)
	if err != nil {
		return nil, nil, err
	}
	var routes []ingress.ProxyRoute
	var tunnelled []string
	for _, host := range previous {
		same := func(d string) bool { return strings.EqualFold(d, host) }
		_, unrouted := plan.unrouted[host]
		_, _, dup := firstDuplicateHost(dashboardRouteOwner, []string{host}, claimed)
		if dup || unrouted ||
			slices.ContainsFunc(services, func(s store.DesiredService) bool { return slices.ContainsFunc(s.Domains, same) }) ||
			slices.ContainsFunc(sites, func(s store.StaticSite) bool { return slices.ContainsFunc(s.Domains, same) }) {
			continue
		}
		claimed[host] = dashboardRouteOwner
		routes = append(routes, ingress.ProxyRoute{Hosts: []string{host}, BackendDial: c.dashboardDial, RequestHeaders: controlPlaneHopHeaders()})
		// A tunnel ends TLS in front, so no public CA can validate the host here.
		if c.tunnelRoutes != nil && slices.Contains(c.tunnelRoutes(ctx), host) {
			tunnelled = append(tunnelled, host)
		}
	}
	return routes, tunnelled, nil
}

// reservePlatformHosts claims the platform's own hostnames before any app,
// static site or standalone domain is planned, so an older or direct-write
// row naming one of them can never take its route.
func (c *Controller) reservePlatformHosts(ctx context.Context, claimed map[string]string, settings store.IngressSettings, registry store.RegistrySettings, status store.StatusPageSettings) error {
	reserve := func(host, owner string) {
		if _, taken := claimed[host]; host != "" && !taken {
			claimed[host] = owner
		}
	}
	// Same conditions as the routes appended later, so a host is never
	// reserved for a platform route that will not exist this pass.
	if c.dashboardDial != "" {
		reserve(settings.PrimaryDomain, dashboardRouteOwner)
	}
	if registry.Enabled && c.registryDial != "" {
		reserve(registry.Host, registryRouteOwner)
	}
	if status.Enabled && c.dashboardDial != "" {
		reserve(status.CustomDomain, statusPageRouteOwner)
	}
	if c.modelHosts == nil || c.dashboardDial == "" {
		return nil
	}
	hosts, err := c.modelHosts.ModelHosts(ctx)
	if err != nil {
		return err
	}
	for _, h := range hosts {
		reserve(h, modelRouteOwner)
	}
	return nil
}

// isPlatformOwner reports whether owner is one of the platform's own routes.
func isPlatformOwner(owner string) bool {
	switch owner {
	case dashboardRouteOwner, registryRouteOwner, statusPageRouteOwner, modelRouteOwner:
		return true
	}
	return false
}
