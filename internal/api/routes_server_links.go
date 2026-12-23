package api

import "net/http"

// registerServerLinkRoutes registers links to other servers. Links span the whole instance, so tenants
// get none of these. Everything that adds access also needs a fresh step-up.
func (rt *Router) registerServerLinkRoutes(mux *http.ServeMux) {
	// ref: 437de7ce2266
	// Links with the access each one has, and whether linking can run now.
	mux.HandleFunc("GET /api/v1/server-links", rt.requireAbility(AbilityReadSensitive, rt.handleListServerLinks))
	// One link with the access it has.
	mux.HandleFunc("GET /api/v1/server-links/{id}", rt.requireAbility(AbilityReadSensitive, rt.handleGetServerLink))
	// What the other server shares about itself, asked live. Information, not proof.
	mux.HandleFunc("GET /api/v1/server-links/{id}/status", rt.requireAbility(AbilityReadSensitive, rt.handleGetServerLinkStatus))
	// The phrase to compare with the other server before confirming.
	mux.HandleFunc("GET /api/v1/server-links/{id}/pairing", rt.requireAbility(AbilityRoot, rt.handleGetServerLinkPairing))
	// Creates a one-time invitation, returned once and never stored.
	mux.HandleFunc("POST /api/v1/server-links/invitations", rt.requireAbility(AbilityRoot, rt.handleInviteServerLink))
	// Uses an invitation from another server.
	mux.HandleFunc("POST /api/v1/server-links/accept", rt.requireAbility(AbilityRoot, rt.handleAcceptServerLink))
	// Confirms the pairing with the phrase and the access the other server gets, none by default.
	mux.HandleFunc("POST /api/v1/server-links/{id}/confirm", rt.requireAbility(AbilityRoot, rt.handleConfirmServerLink))
	// Replaces what the other server may do here.
	mux.HandleFunc("PUT /api/v1/server-links/{id}/grants", rt.requireAbility(AbilityRoot, rt.handleSetServerLinkGrants))
	// Stops a link until it is resumed. No step-up, because it only removes access.
	mux.HandleFunc("POST /api/v1/server-links/{id}/suspend", rt.requireAbility(AbilityRoot, rt.handleSuspendServerLink))
	// Allows a suspended link again, for example after a restore.
	mux.HandleFunc("POST /api/v1/server-links/{id}/resume", rt.requireAbility(AbilityRoot, rt.handleResumeServerLink))
	// Cancels a pairing or revokes a link for good. Works without the engine, the other server or a step-up.
	mux.HandleFunc("DELETE /api/v1/server-links/{id}", rt.requireAbility(AbilityRoot, rt.handleRevokeServerLink))
}
