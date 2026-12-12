package api

import "net/http"

// registerStandbyRoutes registers the control plane standby copy routes.
// The copy ships the whole database, so reading and changing it are AbilityRoot.
func (rt *Router) registerStandbyRoutes(mux *http.ServeMux) {
	// ref: 07e893dc3a54
	// Status of the control plane standby copy.
	mux.HandleFunc("GET /api/v1/system/control-plane-standby", rt.requireAbility(AbilityRoot, rt.handleGetControlPlaneStandby))
	// Choose, tune or turn off the control plane standby copy.
	mux.HandleFunc("PUT /api/v1/system/control-plane-standby", rt.requireAbility(AbilityRoot, rt.handleSetControlPlaneStandby))
}
