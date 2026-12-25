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
	// Deploy on the source app; the handler also checks read on it and deploy on each target.
	mux.HandleFunc("POST /api/v1/apps/{name}/settings/copy", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCopyAppSettings))
	mux.HandleFunc("GET /api/v1/apps/{name}/watch", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppWatch))
	mux.HandleFunc("POST /api/v1/apps/{name}/watch/stop", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleStopAppWatch))
	mux.HandleFunc("GET /api/v1/apps/{name}/rollback-targets", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListRollbackTargets))
	// The paths checked after every deploy and what a failure does.
	mux.HandleFunc("GET /api/v1/apps/{name}/smoke-checks", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetSmokeChecks))
	// Deploy tier: a failed check can roll the app back.
	mux.HandleFunc("PUT /api/v1/apps/{name}/smoke-checks", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handlePutSmokeChecks))
	// Runs the saved smoke checks against the current deploy now.
	mux.HandleFunc("POST /api/v1/apps/{name}/smoke-checks/run", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleRunSmokeChecks))
	// The smoke check results recorded for one deploy.
	mux.HandleFunc("GET /api/v1/apps/{name}/deploys/{deployId}/smoke", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetDeploySmoke))
	// Root: the result spans every app and names files on the host.
	mux.HandleFunc("GET /api/v1/system/images/integrity", rt.requireAbility(AbilityRoot, rt.handleGetImageIntegrity))
	mux.HandleFunc("POST /api/v1/system/images/integrity", rt.requireAbility(AbilityRoot, rt.handleCheckImageIntegrity))
}
