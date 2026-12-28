package api

import "net/http"

// registerHostActionRoutes wires the root only changes to the control plane server.
func (rt *Router) registerHostActionRoutes(mux *http.ServeMux) {
	// ref: 6333394dccbf
	// Previews CasaOS or Umbrel folders on this server; creates apps only when confirmed.
	mux.HandleFunc("GET /api/v1/system/host-actions", rt.requireAbility(AbilityRoot, rt.handleGetHostActions))
	mux.HandleFunc("POST /api/v1/system/host-actions/power", rt.requireAbility(AbilityRoot, rt.handleHostPower))
	mux.HandleFunc("POST /api/v1/system/host-actions/power/cancel", rt.requireAbility(AbilityRoot, rt.handleHostPowerCancel))
	mux.HandleFunc("POST /api/v1/system/host-actions/ssh", rt.requireAbility(AbilityRoot, rt.handleHostSSHApply))
	mux.HandleFunc("POST /api/v1/system/host-actions/ssh/confirm", rt.requireAbility(AbilityRoot, rt.handleHostSSHConfirm))
	mux.HandleFunc("POST /api/v1/system/host-actions/ssh/rollback", rt.requireAbility(AbilityRoot, rt.handleHostSSHRollback))
	mux.HandleFunc("POST /api/v1/system/host-actions/docker", rt.requireAbility(AbilityRoot, rt.handleHostDocker))
	mux.HandleFunc("POST /api/v1/system/host-actions/docker/revert", rt.requireAbility(AbilityRoot, rt.handleHostDockerRevert))
}
