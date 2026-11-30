package ingress

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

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
