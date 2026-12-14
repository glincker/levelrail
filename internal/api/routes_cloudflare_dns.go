package api

import "net/http"

// registerCloudflareDNSRoutes lists the Cloudflare DNS editor routes. All are root only and audited;
// bulk or replacing imports and forced edits of records Levelrail did not create need step-up.
func (rt *Router) registerCloudflareDNSRoutes(mux *http.ServeMux) {
	// ref: 1223d5a3bdf4
	// Lists every DNS record of a zone with its owner marker.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone}/dns", rt.requireAbility(AbilityRoot, rt.handleListCloudflareDNS))
	// Creates a record and tags it with the ownership marker.
	mux.HandleFunc("POST /api/v1/cloudflare/zones/{zone}/dns", rt.requireAbility(AbilityRoot, rt.handleCreateCloudflareDNS))
	// Updates a record; one Levelrail did not create answers 409 unless force=true, which needs step-up.
	mux.HandleFunc("PATCH /api/v1/cloudflare/zones/{zone}/dns/{id}", rt.requireAbility(AbilityRoot, rt.handlePatchCloudflareDNS))
	// Deletes a record; one Levelrail did not create answers 409 unless force=true, which needs step-up.
	mux.HandleFunc("DELETE /api/v1/cloudflare/zones/{zone}/dns/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteCloudflareDNS))
	// Exports the zone as a BIND file or JSON.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone}/dns/export", rt.requireAbility(AbilityRoot, rt.handleExportCloudflareDNS))
	// Plans or applies a BIND or JSON import in merge or replace mode; dry run needs no step-up, replace and bulk applies do.
	mux.HandleFunc("POST /api/v1/cloudflare/zones/{zone}/dns/import", rt.requireAbility(AbilityRoot, rt.handleImportCloudflareDNS))
}
