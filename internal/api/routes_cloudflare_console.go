package api

import "net/http"

// registerCloudflareConsoleRoutes lists the Cloudflare console routes. Every write accepts
// ?dry_run=true or {"dry_run":true} and then answers the change plan without calling Cloudflare.
func (rt *Router) registerCloudflareConsoleRoutes(mux *http.ServeMux) {
	// ref: f161fedf06ee
	// Lists the zones the hub token sees with plan, status, nameservers and the main settings.
	mux.HandleFunc("GET /api/v1/cloudflare/zones", rt.requireAbility(AbilityRoot, rt.hubRead("zones", rt.handleListCloudflareZones)))
	// Returns one zone by id or by name.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone}", rt.requireAbility(AbilityRoot, rt.hubRead("zones", rt.handleGetCloudflareZone)))
	// Changes ssl, always_use_https, min_tls_version, development_mode or cache_level; supports dry run and returns the diff.
	mux.HandleFunc("PATCH /api/v1/cloudflare/zones/{zone}/settings", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvZone, rt.handlePatchCloudflareZoneSettings)))
	// Starts an inventory sync of the given kinds (all when empty) and answers 202 with the run id.
	mux.HandleFunc("POST /api/v1/cloudflare/sync", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleStartCloudflareSync)))
	// Returns the latest sync run of each kind and when anything last synced.
	mux.HandleFunc("GET /api/v1/cloudflare/sync", rt.requireAbility(AbilityRoot, rt.handleGetCloudflareSync))
	// Lists cached Cloudflare objects, filtered by kind, zone, managed_by, drift or name.
	mux.HandleFunc("GET /api/v1/cloudflare/inventory", rt.requireAbility(AbilityRoot, rt.handleListCloudflareInventory))
	// Counts cached objects per kind, tunnel health and open drift for the dashboard cards.
	mux.HandleFunc("GET /api/v1/cloudflare/inventory/summary", rt.requireAbility(AbilityRoot, rt.handleCloudflareInventorySummary))
	// Lists objects that changed or vanished at Cloudflare since Levelrail last wrote them, with the field diff.
	mux.HandleFunc("GET /api/v1/cloudflare/drift", rt.requireAbility(AbilityRoot, rt.handleListCloudflareDrift))
	// Resolves one drifted object: adopt the remote state, ignore it, or revert Cloudflare to the stored state; supports dry run.
	mux.HandleFunc("POST /api/v1/cloudflare/drift/{kind}/{cf_id}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleResolveCloudflareDrift)))
}
