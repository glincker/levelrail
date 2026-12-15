package api

import "net/http"

func (rt *Router) registerDigitalOceanHubRoutes(mux *http.ServeMux) {
	// ref: 47e47847e48c
	// Returns the DigitalOcean connection and the last token check, never the token.
	mux.HandleFunc("GET /api/v1/digitalocean", rt.requireAbility(AbilityRoot, rt.handleGetDigitalOceanHub))
	// Validates a DigitalOcean API token, stores it in the secrets manager and records which inventory it can read.
	mux.HandleFunc("PUT /api/v1/digitalocean", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handlePutDigitalOceanHub)))
	// Re-runs the read-only check of the stored DigitalOcean token.
	mux.HandleFunc("POST /api/v1/digitalocean/recheck", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRecheckDigitalOceanHub)))
	// Disconnects DigitalOcean and deletes the stored token.
	mux.HandleFunc("DELETE /api/v1/digitalocean", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleDeleteDigitalOceanHub)))
	// Lists droplets, regions, sizes, domains, domain records (domain), volumes, firewalls, load balancers or Kubernetes clusters (kind, limit, offset), served from a short cache.
	mux.HandleFunc("GET /api/v1/digitalocean/inventory", rt.requireAbility(AbilityRoot, rt.hubReadTTL(digitalOceanCacheKind, rt.digitalOceanTTL, rt.handleDigitalOceanInventory)))
}
