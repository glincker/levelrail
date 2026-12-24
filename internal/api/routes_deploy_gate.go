package api

import "net/http"

// registerDeployGateRoutes wires the readiness gate timeline, per-app gate
// settings and pinned rollback targets.
func (rt *Router) registerDeployGateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/deploys/{deployId}/gate", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetDeployGate))
	mux.HandleFunc("GET /api/v1/apps/{name}/deploy-safety", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetDeploySafety))
	// Deploy tier, like auto-rollback: these thresholds decide when a
	// release takes traffic and when it is rolled back.
	mux.HandleFunc("PUT /api/v1/apps/{name}/deploy-safety", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handlePutDeploySafety))
	// Read on the source and deploy on each target are checked in the handler.
	mux.HandleFunc("POST /api/v1/apps/{name}/settings/copy", rt.requireAbility(AbilityDeploy, rt.handleCopyAppSettings))
	mux.HandleFunc("GET /api/v1/apps/{name}/watch", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppWatch))
	mux.HandleFunc("POST /api/v1/apps/{name}/watch/stop", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleStopAppWatch))
	mux.HandleFunc("GET /api/v1/apps/{name}/rollback-targets", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListRollbackTargets))
	// Root: the result spans every app and names files on the host.
	mux.HandleFunc("GET /api/v1/system/images/integrity", rt.requireAbility(AbilityRoot, rt.handleGetImageIntegrity))
	mux.HandleFunc("POST /api/v1/system/images/integrity", rt.requireAbility(AbilityRoot, rt.handleCheckImageIntegrity))
}
