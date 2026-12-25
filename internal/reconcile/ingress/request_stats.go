package ingress

import (
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/ingress"
)

// platformParts names the platform's own routes for the firewall's traffic split.
var platformParts = map[string]string{
	dashboardRouteOwner:  edgefw.PlatformDashboard,
	registryRouteOwner:   edgefw.PlatformRegistry,
	statusPageRouteOwner: edgefw.PlatformStatusPage,
	modelRouteOwner:      edgefw.PlatformModels,
}

// firewallHostOwners says which app, or which part of the platform, answers each routed host.
func firewallHostOwners(claimedHosts map[string]string) map[string]edgefw.Owner {
	out := make(map[string]edgefw.Owner, len(claimedHosts))
	for host, owner := range claimedHosts {
		o := edgefw.Owner{Kind: edgefw.OwnerApp, Name: owner}
		if part, ok := platformParts[owner]; ok {
			o = edgefw.Owner{Kind: edgefw.OwnerPlatform, Name: part}
		} else if owner == standaloneRouteOwner {
			o = edgefw.Owner{Kind: edgefw.OwnerDomain}
		}
		out[host] = o
	}
	return out
}

// appHostOwners keeps the hosts an app owns, leaving out the platform's own
// dashboard, registry and model routes.
func appHostOwners(claimedHosts map[string]string) map[string]string {
	owners := make(map[string]string, len(claimedHosts))
	for host, owner := range claimedHosts {
		switch owner {
		case dashboardRouteOwner, registryRouteOwner, modelRouteOwner, standaloneRouteOwner:
			continue
		}
		owners[host] = owner
	}
	return owners
}

// publishRequestHostOwners tells the request stats aggregator and the firewall which app owns each routed host.
func (c *Controller) publishRequestHostOwners(claimedHosts map[string]string) {
	edgefw.Default().Stats.SetOwners(firewallHostOwners(claimedHosts))
	owners := appHostOwners(claimedHosts)
	edgefw.Default().SetRoutedHosts(owners)
	// A host that left or changed hands must not show its old rows to the new owner.
	for _, key := range ingress.DefaultRequestStats().ReplaceHostOwners(owners) {
		ingress.DefaultAccessLog().Purge(key)
	}
}
