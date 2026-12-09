package ingress

import "github.com/glincker/levelrail/internal/ingress"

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

// publishRequestHostOwners tells the request stats aggregator which app owns each routed host.
func (c *Controller) publishRequestHostOwners(claimedHosts map[string]string) {
	owners := appHostOwners(claimedHosts)
	// A host that left or changed hands must not show its old rows to the new owner.
	for _, key := range ingress.DefaultRequestStats().ReplaceHostOwners(owners) {
		ingress.DefaultAccessLog().Purge(key)
	}
}
