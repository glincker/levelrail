package api

import "net/http"

// registerPipelineRoutes mounts the CI/CD pipeline endpoints. Reads are
// AbilityRead, editing definitions is AbilityWrite, and anything that starts,
// cancels, or approves a run is AbilityDeploy since a run can build and
// deploy. Approval gates additionally enforce their own required ability.
func (rt *Router) registerPipelineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/pipelines", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelines))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipelines", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleCreatePipeline))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipelines/{pname}", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPipeline))
	mux.HandleFunc("PUT /api/v1/apps/{name}/pipelines/{pname}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleUpdatePipeline))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/pipelines/{pname}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeletePipeline))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipelines/{pname}/runs", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.idempotent(rt.handleStartPipelineRun)))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineRuns))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs/{id}", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPipelineRun))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs/{id}/logs", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineRunLogs))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs/{id}/logs/stream", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.withStreamReauth(appResourceFromPath, rt.handleStreamPipelineRunLogs)))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/cancel", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCancelPipelineRun))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/rerun", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.idempotent(rt.handleRerunPipelineRun)))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/jobs/{key}/retry", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.idempotent(rt.handleRetryPipelineJob)))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/jobs/{key}/cancel", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCancelPipelineJob))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/approvals/{approval}", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleDecidePipelineApproval))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/hold", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleDecidePipelineRunHold))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs/{id}/artifacts", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineRunArtifacts))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs/{id}/artifacts/{aid}/download", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleDownloadPipelineArtifact))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipelines/{pname}/webhook", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPipelineWebhook))
	mux.HandleFunc("PUT /api/v1/apps/{name}/pipelines/{pname}/webhook", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetPipelineWebhook))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/pipelines/{pname}/webhook", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeletePipelineWebhook))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipelines/{pname}/webhook/rotate", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleRotatePipelineWebhook))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipelines/{pname}/webhook/deliveries", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineWebhookDeliveries))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipelines/{pname}/webhook/deliveries/{did}/replay", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleReplayPipelineWebhookDelivery))
	mux.HandleFunc("POST /api/v1/hooks/pipeline/{id}/{token}", rt.handlePipelineWebhook)
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/status-link", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCreatePipelineStatusLink))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/pipeline-runs/{id}/status-link", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleRevokePipelineStatusLinks))
	mux.HandleFunc("GET /api/v1/hooks/pipeline-status/{token}", rt.handlePublicPipelineStatus)
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-checks", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineRequiredChecks))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-triggers", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineTriggers))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-cache", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPipelineStepCache))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/pipeline-cache", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleClearPipelineStepCache))
	mux.HandleFunc("GET /api/v1/pipelines/cache-volumes", rt.requireAbility(AbilityRead, rt.handleListPipelineCacheVolumes))
	mux.HandleFunc("POST /api/v1/pipelines/cache-volumes/prune", rt.requireAbility(AbilityRoot, rt.handlePrunePipelineCacheVolumes))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-sync", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPipelineSync))
	mux.HandleFunc("PUT /api/v1/apps/{name}/pipeline-sync", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetPipelineSync))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-sync", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleRunPipelineSync))
	mux.HandleFunc("GET /api/v1/pipelines/templates", rt.requireAbility(AbilityRead, rt.handleListPipelineTemplates))
	mux.HandleFunc("GET /api/v1/pipelines/templates/{id}", rt.requireAbility(AbilityRead, rt.handleGetPipelineTemplate))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs/{id}/fixes", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineRunFixes))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/fixes/apply", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleApplyPipelineRunFix))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipeline-runs/{id}/fix-request", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPipelineRunFixRequest))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipeline-runs/{id}/fix-request", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleProposePipelineRunFix))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipelines/{pname}/insights", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handlePipelineInsights))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipelines/{pname}/tests", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListPipelineTests))
	mux.HandleFunc("GET /api/v1/apps/{name}/pipelines/{pname}/tests/{tid}", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPipelineTest))
	mux.HandleFunc("POST /api/v1/apps/{name}/pipelines/{pname}/tests/{tid}/mute", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleMutePipelineTest))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/pipelines/{pname}/test-mutes/{mid}", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleUnmutePipelineTest))
	mux.HandleFunc("POST /api/v1/pipelines/edit", rt.requireAbility(AbilityRead, rt.handleEditPipeline))
	mux.HandleFunc("POST /api/v1/pipelines/graph", rt.requireAbility(AbilityRead, rt.handlePipelineGraph))
	mux.HandleFunc("GET /api/v1/projects/{id}/artifact-retention", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetArtifactRetention)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/artifact-retention", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSetArtifactRetention)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/artifact-retention", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteArtifactRetention)))
	mux.HandleFunc("GET /api/v1/projects/{id}/pipelines", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListProjectPipelines)))
	mux.HandleFunc("GET /api/v1/projects/{id}/pipelines/{pname}", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProjectPipeline)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/pipelines/{pname}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handlePutProjectPipeline)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/pipelines/{pname}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteProjectPipeline)))
	mux.HandleFunc("POST /api/v1/projects/{id}/pipelines/{pname}/apply", rt.requireAbility(AbilityDeploy, rt.requireProjectAccess(AbilityDeploy, rt.handleApplyProjectPipeline)))
	rt.registerScopedPipelineRoutes(mux)
	mux.HandleFunc("POST /api/v1/pipelines/validate", rt.requireAbility(AbilityRead, rt.handleValidatePipeline))
	mux.HandleFunc("POST /api/v1/pipelines/filters", rt.requireAbility(AbilityRead, rt.handlePipelineFilters))
	mux.HandleFunc("GET /api/v1/pipelines/schema", rt.requireAbility(AbilityRead, rt.handlePipelineSchema))
	mux.HandleFunc("GET /api/v1/pipelines/oidc", rt.requireAbility(AbilityRead, rt.handleGetPipelineOIDCInfo))
	mux.HandleFunc("POST /api/v1/pipelines/oidc/rotate-key", rt.requireAbility(AbilityRoot, rt.handleRotatePipelineOIDCKey))
}

// WithPipelines enables the pipeline endpoints. runner may be nil, in which
// case definitions can be edited but starting, cancelling, and re-running
// return 501.
func WithPipelines(st PipelineStore, runner PipelineRunner) Option {
	return func(rt *Router) {
		rt.pipelineStore = st
		rt.pipelineRunner = runner
		rt.pipelineExtras, _ = st.(PipelineExtraStore)
	}
}
