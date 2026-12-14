package api

import "net/http"

func (rt *Router) registerHetznerHubRoutes(mux *http.ServeMux) {
	// ref: cbbec349068d
	// Returns the Hetzner Cloud connection and the last token check, never the token.
	mux.HandleFunc("GET /api/v1/hetzner", rt.requireAbility(AbilityRoot, rt.handleGetHetznerHub))
	// Validates a Hetzner Cloud API token, stores it in the secrets manager and records which inventory it can read.
	mux.HandleFunc("PUT /api/v1/hetzner", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handlePutHetznerHub)))
	// Re-runs the read-only check of the stored Hetzner token.
	mux.HandleFunc("POST /api/v1/hetzner/recheck", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRecheckHetznerHub)))
	// Disconnects Hetzner and deletes the stored token.
	mux.HandleFunc("DELETE /api/v1/hetzner", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleDeleteHetznerHub)))
	// Lists servers, firewalls, volumes, floating IPs or primary IPs of the project (kind, limit, offset), served from a short cache.
	mux.HandleFunc("GET /api/v1/hetzner/inventory", rt.requireAbility(AbilityRoot, rt.hubReadTTL(hetznerCacheKind, rt.hetznerTTL, rt.handleHetznerInventory)))
}
