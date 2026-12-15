package api

import "net/http"

func (rt *Router) registerProviderHubRoutes(mux *http.ServeMux) {
	// Lists provider objects (servers, firewalls, networks, volumes, DNS zones, load balancers) across every connected hub from each hub's cached reads (hub, kind, region, q, unlinked, limit, offset). One failing hub is reported in errors and never fails the call.
	mux.HandleFunc("GET /api/v1/hubs/inventory", rt.requireAbility(AbilityRoot, rt.handleHubsInventory))
	// ref: 8b973baf7dd7
	// Lists every provider hub with its stored connection state and enabled features, without calling the provider. Cached counters are included for root callers only.
	mux.HandleFunc("GET /api/v1/hubs", rt.requireAbility(AbilityRead, rt.handleListHubs))
	// ref: 0c5e7d21b4a9
	// Returns one provider hub by id in the same shape as a list entry, without calling the provider. Unknown ids answer 404 hub_not_found. Cached counters are included for root callers only.
	mux.HandleFunc("GET /api/v1/hubs/{id}", rt.requireAbility(AbilityRead, rt.handleGetProviderHub))
}
