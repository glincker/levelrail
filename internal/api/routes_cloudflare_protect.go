package api

import "net/http"

// registerCloudflareProtectRoutes lists the protect routes: status and plan are read only, the rest change Cloudflare and are audited root writes.
func (rt *Router) registerCloudflareProtectRoutes(mux *http.ServeMux) {
	// ref: 006d9a1610dc
	// Reports how the dashboard or one app is exposed, with findings and a posture score.
	mux.HandleFunc("GET /api/v1/cloudflare/protect/status", rt.requireAbility(AbilityRoot, rt.handleCloudflareProtectStatus))
	// Builds and stores a protect plan from read-only state; nothing is written to Cloudflare.
	mux.HandleFunc("POST /api/v1/cloudflare/protect/plan", rt.requireAbility(AbilityRoot, rt.handleCloudflareProtectPlan))
	// Applies a stored plan except closing ports; needs step-up unless dry_run, and reverts on its own unless confirmed.
	mux.HandleFunc("POST /api/v1/cloudflare/protect/apply", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleCloudflareProtectApply)))
	// Confirms a rollout from the protected hostname with a valid Access assertion; answers 409 confirm_wrong_path otherwise.
	mux.HandleFunc("POST /api/v1/cloudflare/protect/confirm", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleCloudflareProtectConfirm)))
	// Closes the open ports of a confirmed rollout, or lists the host commands that do; needs step-up unless dry_run.
	mux.HandleFunc("POST /api/v1/cloudflare/protect/close-ports", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleCloudflareProtectClosePorts)))
	// Reverts a rollout in reverse order; always allowed with no step-up because it is the safety path.
	mux.HandleFunc("POST /api/v1/cloudflare/protect/rollback", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleCloudflareProtectRollback)))
	// Lists recent rollouts with their steps and states.
	mux.HandleFunc("GET /api/v1/cloudflare/protect/rollouts", rt.requireAbility(AbilityRoot, rt.handleCloudflareProtectRollouts))
}
