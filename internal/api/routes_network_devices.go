package api

import "net/http"

// registerNetworkDeviceRoutes registers network gear. Root for changes: they point the control plane at an address.
func (rt *Router) registerNetworkDeviceRoutes(mux *http.ServeMux) {
	rt.registerNetworkDeviceSNMPRoutes(mux)
	// Lists added network devices with their last reachability check.
	mux.HandleFunc("GET /api/v1/network-devices", rt.requireAbility(AbilityRead, rt.handleListNetworkDevices))
	rt.registerLANAddressRoutes(mux)
	rt.registerPortMappingRoutes(mux)
	// Scans private ranges of this server's networks for hosts with open web ports.
	mux.HandleFunc("POST /api/v1/network-devices/scan", rt.requireAbility(AbilityRoot, rt.handleScanNetworkDevices))
	// Adds a network device and checks it at once.
	mux.HandleFunc("POST /api/v1/network-devices", rt.requireAbility(AbilityRoot, rt.handleCreateNetworkDevice))
	// Changes a network device and checks it again.
	mux.HandleFunc("PUT /api/v1/network-devices/{id}", rt.requireAbility(AbilityRoot, rt.handleUpdateNetworkDevice))
	// Removes a network device.
	mux.HandleFunc("DELETE /api/v1/network-devices/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteNetworkDevice))
	// Router and switch configuration backups. Exports hold device passwords, so content is root only.
	mux.HandleFunc("GET /api/v1/device-configs", rt.requireAbility(AbilityRead, rt.handleListDeviceConfigs))
	mux.HandleFunc("POST /api/v1/device-configs", rt.requireAbility(AbilityRoot, rt.handleCreateDeviceConfig))
	mux.HandleFunc("PUT /api/v1/device-configs/{id}", rt.requireAbility(AbilityRoot, rt.handleUpdateDeviceConfig))
	mux.HandleFunc("DELETE /api/v1/device-configs/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteDeviceConfig))
	mux.HandleFunc("POST /api/v1/device-configs/{id}/run", rt.requireAbility(AbilityRoot, rt.handleRunDeviceConfig))
	mux.HandleFunc("POST /api/v1/device-configs/{id}/ack", rt.requireAbility(AbilityRoot, rt.handleAckDeviceConfig))
	mux.HandleFunc("GET /api/v1/device-configs/{id}/versions", rt.requireAbility(AbilityRead, rt.handleListDeviceConfigVersions))
	mux.HandleFunc("GET /api/v1/device-configs/{id}/versions/{version}", rt.requireAbility(AbilityRoot, rt.handleDownloadDeviceConfigVersion))
	mux.HandleFunc("GET /api/v1/device-configs/{id}/versions/{version}/diff", rt.requireAbility(AbilityRoot, rt.handleDiffDeviceConfigVersion))
}
