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
	// Starts poweron, shutdown (graceful, step-up) or reboot on a server; dry_run answers the plan and the action id is polled on /actions/{id}.
	mux.HandleFunc("POST /api/v1/hetzner/servers/{id}/actions/{action}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvHetzner, rt.handleHetznerServerAction)))
	// Replaces the labels of a server; dry_run answers the plan and changes nothing.
	mux.HandleFunc("PATCH /api/v1/hetzner/servers/{id}/labels", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvHetzner, rt.handleHetznerServerLabels)))
	// Replaces the rule list of a firewall; a change that removes rules needs step-up, dry_run answers the plan.
	mux.HandleFunc("PUT /api/v1/hetzner/firewalls/{id}/rules", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvHetzner, rt.handleHetznerFirewallRules)))
	// Deletes a server after step-up and a confirm field equal to its name; dry_run answers the plan.
	mux.HandleFunc("DELETE /api/v1/hetzner/servers/{id}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvHetzner, rt.handleHetznerServerDelete)))
	// Reads the status of one Hetzner action started by a write.
	mux.HandleFunc("GET /api/v1/hetzner/actions/{id}", rt.requireAbility(AbilityRoot, rt.handleGetHetznerAction))
}
