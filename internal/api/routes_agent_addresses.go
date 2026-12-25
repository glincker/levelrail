package api

import "net/http"

func (rt *Router) registerAgentAddressRoutes(mux *http.ServeMux) {
	// ref: 3a2e59b7ed40
	// Lists which address each server dials and how to move it, root because it names every server.
	mux.HandleFunc("GET /api/v1/mesh/agent-addresses", rt.requireAbility(AbilityRoot, rt.handleGetAgentAddresses))
	// Puts one more name into the agent server certificate, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/mesh/agent-addresses", rt.requireAbility(AbilityRoot, rt.handleAddAgentAddress))
	// Servers that still dial a forgotten address cannot connect again, so AbilityRoot.
	mux.HandleFunc("DELETE /api/v1/mesh/agent-addresses/{address}", rt.requireAbility(AbilityRoot, rt.handleForgetAgentAddress))
}
