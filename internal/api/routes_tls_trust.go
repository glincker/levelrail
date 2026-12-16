package api

import "net/http"

// registerTLSTrustRoutes wires the operator's own root CA trust anchors.
func (rt *Router) registerTLSTrustRoutes(mux *http.ServeMux) {
	// ref: 68dbdca99629
	// List the root CA certificates this server trusts in addition to the system roots.
	mux.HandleFunc("GET /api/v1/tls/trust", rt.requireAbility(AbilityRoot, rt.handleListTLSTrust))
	// Add one root CA certificate to the trusted set, or preview it with dry_run.
	mux.HandleFunc("POST /api/v1/tls/trust", rt.requireAbility(AbilityRoot, rt.handleAddTLSTrust))
	// Remove one root CA certificate from the trusted set.
	mux.HandleFunc("DELETE /api/v1/tls/trust/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteTLSTrust))
	// Download the trusted root CA certificates as one PEM bundle, for nodes and build images.
	mux.HandleFunc("GET /api/v1/tls/trust/bundle.pem", rt.requireAbility(AbilityReadSensitive, rt.handleTLSTrustBundle))
}
