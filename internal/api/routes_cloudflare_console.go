package api

import "net/http"

// registerCloudflareConsoleRoutes lists the Cloudflare console routes. Every write accepts
// ?dry_run=true or {"dry_run":true} and then answers the change plan without calling Cloudflare.
func (rt *Router) registerCloudflareConsoleRoutes(mux *http.ServeMux) {
	// ref: f161fedf06ee
	// Lists the zones the hub token sees with plan, status, nameservers and the main settings.
	mux.HandleFunc("GET /api/v1/cloudflare/zones", rt.requireAbility(AbilityRoot, rt.handleListCloudflareZones))
	// Returns one zone by id or by name.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone}", rt.requireAbility(AbilityRoot, rt.handleGetCloudflareZone))
	// Changes ssl, always_use_https, min_tls_version, development_mode or cache_level; supports dry run and returns the diff.
	mux.HandleFunc("PATCH /api/v1/cloudflare/zones/{zone}/settings", rt.requireAbility(AbilityRoot, rt.handlePatchCloudflareZoneSettings))
}
