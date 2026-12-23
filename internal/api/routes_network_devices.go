package api

import "net/http"

// registerNetworkDeviceRoutes registers network gear. Root for changes: they point the control plane at an address.
func (rt *Router) registerNetworkDeviceRoutes(mux *http.ServeMux) {
	// Lists added network devices with their last reachability check.
	mux.HandleFunc("GET /api/v1/network-devices", rt.requireAbility(AbilityRead, rt.handleListNetworkDevices))
	// Adds a network device and checks it at once.
	mux.HandleFunc("POST /api/v1/network-devices", rt.requireAbility(AbilityRoot, rt.handleCreateNetworkDevice))
	// Changes a network device and checks it again.
	mux.HandleFunc("PUT /api/v1/network-devices/{id}", rt.requireAbility(AbilityRoot, rt.handleUpdateNetworkDevice))
	// Removes a network device.
	mux.HandleFunc("DELETE /api/v1/network-devices/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteNetworkDevice))
}
