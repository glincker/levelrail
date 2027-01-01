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
	// Routes that answer slower after one deploy than before it.
	mux.HandleFunc("GET /api/v1/apps/{name}/deploys/{deployId}/slow-routes", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetDeploySlowRoutes))
	// Says whether errors, latency, CPU or memory got worse after one deploy.
	mux.HandleFunc("GET /api/v1/apps/{name}/deploys/{deployId}/impact", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetDeployImpact))
	// What the app's API document and start page showed after a deploy.
	mux.HandleFunc("GET /api/v1/apps/{name}/api-changes", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAPIChanges))
	// Operations in the API document of the newest deploy, or of the deploy named.
	mux.HandleFunc("GET /api/v1/apps/{name}/api-document", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAPIDocument))
	// The start page check after one deploy. Use latest as the id for the newest deploy.
	mux.HandleFunc("GET /api/v1/apps/{name}/deploys/{deployId}/page-check", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPageCheck))
	// Deploy tier: these make the control plane request the running app and store the result.
	mux.HandleFunc("POST /api/v1/apps/{name}/api-changes/capture", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCaptureAPIContract))
	// Check the running app's start page now and file the result under its deploy.
	mux.HandleFunc("POST /api/v1/apps/{name}/page-check/run", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleRunPageCheck))
	// Root: the result spans every app and names files on the host.
	mux.HandleFunc("GET /api/v1/system/images/integrity", rt.requireAbility(AbilityRoot, rt.handleGetImageIntegrity))
	mux.HandleFunc("POST /api/v1/system/images/integrity", rt.requireAbility(AbilityRoot, rt.handleCheckImageIntegrity))
}
