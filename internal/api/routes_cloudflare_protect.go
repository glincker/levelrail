package api

import "net/http"

// registerCloudflareProtectRoutes lists the read-only protect routes: exposure status and a stored plan, never a Cloudflare write.
func (rt *Router) registerCloudflareProtectRoutes(mux *http.ServeMux) {
	// ref: 006d9a1610dc
	// Reports how the dashboard or one app is exposed, with findings and a posture score.
	mux.HandleFunc("GET /api/v1/cloudflare/protect/status", rt.requireAbility(AbilityRoot, rt.handleCloudflareProtectStatus))
	// Builds and stores a protect plan from read-only state; nothing is written to Cloudflare.
	mux.HandleFunc("POST /api/v1/cloudflare/protect/plan", rt.requireAbility(AbilityRoot, rt.handleCloudflareProtectPlan))
}
