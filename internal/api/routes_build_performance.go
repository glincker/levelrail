package api

import "net/http"

func (rt *Router) registerBuildPerformanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/builds", rt.requireAbility(AbilityRead, rt.handleListBuilds))
	mux.HandleFunc("GET /api/v1/builds/cache", rt.requireAbility(AbilityRead, rt.handleBuildCache))
	// Pruning frees disk shared by every app's builds, so write-sensitive even as a preview.
	mux.HandleFunc("POST /api/v1/builds/cache/prune", rt.requireAbility(AbilityWriteSensitive, rt.handleBuildCachePrune))
	// The report filters reclaims to the caller's apps; budgets change through runtime settings.
	mux.HandleFunc("GET /api/v1/builds/cache/quota", rt.requireAbility(AbilityRead, rt.handleBuildCacheQuota))
	mux.HandleFunc("POST /api/v1/apps/{name}/build-cache/reclaim", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleReclaimAppBuildCache))
	mux.HandleFunc("GET /api/v1/builds/runners", rt.requireAbility(AbilityRead, rt.handleListBuildRunners))
	// A dry run plan only: it reads settings and facts and never creates or destroys a runner.
	mux.HandleFunc("GET /api/v1/builds/runners/elastic/preview", rt.requireAbility(AbilityRoot, rt.handleElasticRunnersPreview))
	// Placement lists fleet nodes and decides which machine builds every app, so root only.
	mux.HandleFunc("GET /api/v1/builds/placement", rt.requireAbility(AbilityRoot, rt.handleGetBuildPlacement))
	mux.HandleFunc("PUT /api/v1/builds/placement", rt.requireAbility(AbilityRoot, rt.handleSetBuildPlacement))
	mux.HandleFunc("GET /api/v1/apps/{name}/build-runner", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppBuildRunner))
	// Choosing where an app builds changes where its source and secrets are read, so deploy rights on the app.
	mux.HandleFunc("PUT /api/v1/apps/{name}/build-runner", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleSetAppBuildRunner))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/build-runner", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleClearAppBuildRunner))
	// A node's tier and an environment's allow-list decide whose builds may reach production, so sensitive writes.
	mux.HandleFunc("PUT /api/v1/nodes/{id}/build-trust", rt.requireAbility(AbilityRoot, rt.handleSetNodeBuildTrust))
	mux.HandleFunc("GET /api/v1/environments/{id}/builders", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleGetEnvironmentBuilders)))
	mux.HandleFunc("PUT /api/v1/environments/{id}/builders", rt.requireAuth(rt.requireEnvironmentGrant(AbilityRead, rt.requireAbility(AbilityWriteSensitive, rt.handleSetEnvironmentBuilders))))
	mux.HandleFunc("GET /api/v1/builders", rt.requireAbility(AbilityRead, rt.handleListBuilders))
	mux.HandleFunc("GET /api/v1/builders/{id}", rt.requireAbility(AbilityRead, rt.handleGetBuilder))
	// Pausing or probing a builder changes where every app's builds may run, so write-sensitive.
	mux.HandleFunc("POST /api/v1/builders/{id}/pause", rt.requireAbility(AbilityWriteSensitive, rt.handlePauseBuilder))
	mux.HandleFunc("POST /api/v1/builders/{id}/resume", rt.requireAbility(AbilityWriteSensitive, rt.handleResumeBuilder))
	mux.HandleFunc("POST /api/v1/builders/{id}/test", rt.requireAbility(AbilityWriteSensitive, rt.handleTestBuilder))
	mux.HandleFunc("GET /api/v1/builds/farm", rt.requireAbility(AbilityRead, rt.handleBuildFarmSummary))
	mux.HandleFunc("GET /api/v1/builds/queue", rt.requireAbility(AbilityRead, rt.handleGetBuildQueue))
	// Holding or killing builds stops every app's deploys, so write-sensitive; kill-all also needs step-up.
	mux.HandleFunc("POST /api/v1/builds/queue/pause", rt.requireAbility(AbilityWriteSensitive, rt.handleBuildQueuePause))
	mux.HandleFunc("POST /api/v1/builds/queue/resume", rt.requireAbility(AbilityWriteSensitive, rt.handleBuildQueueResume))
	mux.HandleFunc("POST /api/v1/builds/queue/drain", rt.requireAbility(AbilityWriteSensitive, rt.handleBuildQueueDrain))
	mux.HandleFunc("POST /api/v1/builds/kill-all", rt.requireAbility(AbilityWriteSensitive, rt.handleKillAllBuilds))
	mux.HandleFunc("GET /api/v1/builds/{id}", rt.requireAbility(AbilityRead, rt.handleGetBuild))
	// The record names an app's builder and digest, so it is hidden unless the caller can see the app's environment.
	mux.HandleFunc("GET /api/v1/builds/{id}/record", rt.requireAbility(AbilityRead, rt.handleGetBuildRecord))
	mux.HandleFunc("POST /api/v1/apps/{name}/builds/{id}/cancel", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCancelBuild))
	mux.HandleFunc("POST /api/v1/apps/{name}/builds/{id}/retry", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.idempotent(rt.handleRetryBuild)))
	mux.HandleFunc("GET /api/v1/apps/{name}/builds/{id}/log-diff", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetBuildLogDiff))
	// The preview reads the repository; applying writes a pipeline or to the repository and holds deploys.
	mux.HandleFunc("GET /api/v1/apps/{name}/test-gate", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetTestGate))
	mux.HandleFunc("POST /api/v1/apps/{name}/test-gate", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleApplyTestGate))
	mux.HandleFunc("GET /api/v1/apps/{name}/build-plan", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetBuildPlan))
	// Same right as deploying an image from a registry: the upload is renamed to a repo only this app owns.
	mux.HandleFunc("POST /api/v1/apps/{name}/local-image", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleLoadLocalImage))
	// The preview shows manifest lines; opening the pull request writes to the repository.
	mux.HandleFunc("GET /api/v1/apps/{name}/vuln-fixes", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetVulnFixes))
	mux.HandleFunc("POST /api/v1/apps/{name}/vuln-fixes/pull-request", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleVulnFixPR))
	mux.HandleFunc("GET /api/v1/apps/{name}/sbom-diff", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetSBOMDiff))
	mux.HandleFunc("GET /api/v1/apps/{name}/build-stats", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleBuildStats))
	mux.HandleFunc("GET /api/v1/apps/{name}/build-speed", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleBuildSpeed))
	mux.HandleFunc("GET /api/v1/build-guardrails", rt.requireAbility(AbilityRead, rt.handleGetBuildGuardrails))
	mux.HandleFunc("GET /api/v1/build-limits", rt.requireAbility(AbilityRead, rt.handleGetBuildLimits))
	// Limits decide when every app's builds are killed, so root only.
	mux.HandleFunc("PUT /api/v1/build-limits", rt.requireAbility(AbilityRoot, rt.handleSetBuildLimits))
	mux.HandleFunc("DELETE /api/v1/build-limits", rt.requireAbility(AbilityRoot, rt.handleResetBuildLimits))
	mux.HandleFunc("GET /api/v1/apps/{name}/build-limits", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppBuildLimits))
	// An app's CPU and memory cap decides how much of the host its builds can take, so root only.
	mux.HandleFunc("PUT /api/v1/apps/{name}/build-limits", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSetAppBuildLimits))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/build-limits", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleResetAppBuildLimits))
}
