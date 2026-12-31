package api

import "net/http"

// registerScopedPipelineRoutes mounts pipelines that belong to the instance or
// to a project instead of an app. Instance ones are root only.
func (rt *Router) registerScopedPipelineRoutes(mux *http.ServeMux) {
	// ref: bd793ebd7866
	mux.HandleFunc("GET /api/v1/instance/pipelines", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleListScopedPipelines)))
	mux.HandleFunc("POST /api/v1/instance/pipelines", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleCreateScopedPipeline)))
	mux.HandleFunc("GET /api/v1/instance/pipelines/{pname}", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleGetPipeline)))
	mux.HandleFunc("PUT /api/v1/instance/pipelines/{pname}", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleUpdateScopedPipeline)))
	mux.HandleFunc("DELETE /api/v1/instance/pipelines/{pname}", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleDeletePipeline)))
	mux.HandleFunc("POST /api/v1/instance/pipelines/{pname}/runs", rt.requireAbility(AbilityRoot, rt.idempotent(rt.instancePipelines(rt.handleStartPipelineRun))))
	mux.HandleFunc("GET /api/v1/instance/pipeline-runs", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleListScopedPipelineRuns)))
	mux.HandleFunc("GET /api/v1/instance/pipeline-runs/{rid}", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleGetPipelineRun)))
	mux.HandleFunc("GET /api/v1/instance/pipeline-runs/{rid}/logs", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleListPipelineRunLogs)))
	mux.HandleFunc("POST /api/v1/instance/pipeline-runs/{rid}/cancel", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleCancelPipelineRun)))
	mux.HandleFunc("POST /api/v1/instance/pipeline-runs/{rid}/rerun", rt.requireAbility(AbilityRoot, rt.idempotent(rt.instancePipelines(rt.handleRerunPipelineRun))))
	mux.HandleFunc("POST /api/v1/instance/pipeline-runs/{rid}/approvals/{approval}", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleDecidePipelineApproval)))
	mux.HandleFunc("GET /api/v1/instance/pipeline-runs/{rid}/logs/stream", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.withStreamReauth(scopedOwnerResource, rt.handleStreamPipelineRunLogs))))
	mux.HandleFunc("POST /api/v1/instance/pipeline-runs/{rid}/jobs/{key}/retry", rt.requireAbility(AbilityRoot, rt.idempotent(rt.instancePipelines(rt.handleRetryPipelineJob))))
	mux.HandleFunc("POST /api/v1/instance/pipeline-runs/{rid}/jobs/{key}/cancel", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleCancelPipelineJob)))
	mux.HandleFunc("POST /api/v1/instance/pipeline-runs/{rid}/hold", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleDecidePipelineRunHold)))
	mux.HandleFunc("GET /api/v1/instance/pipeline-runs/{rid}/artifacts", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleListPipelineRunArtifacts)))
	mux.HandleFunc("GET /api/v1/instance/pipeline-runs/{rid}/artifacts/{aid}/download", rt.requireAbility(AbilityRoot, rt.instancePipelines(rt.handleDownloadPipelineArtifact)))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipelines", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.handleListScopedPipelines))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipelines", rt.requireAbilityForResource(AbilityWrite, scopedProjectResource, rt.requireProjectAccess(AbilityWrite, rt.projectScopedPipelines(rt.handleCreateScopedPipeline))))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipelines/{pname}", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.handleGetPipeline))))
	mux.HandleFunc("PUT /api/v1/projects/{id}/scoped-pipelines/{pname}", rt.requireAbilityForResource(AbilityWrite, scopedProjectResource, rt.requireProjectAccess(AbilityWrite, rt.projectScopedPipelines(rt.handleUpdateScopedPipeline))))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/scoped-pipelines/{pname}", rt.requireAbilityForResource(AbilityWrite, scopedProjectResource, rt.requireProjectAccess(AbilityWrite, rt.projectScopedPipelines(rt.handleDeletePipeline))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipelines/{pname}/runs", rt.requireAbilityForResource(AbilityDeploy, scopedProjectResource, rt.requireProjectAccess(AbilityDeploy, rt.idempotent(rt.projectScopedPipelines(rt.handleStartPipelineRun)))))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipeline-runs", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.handleListScopedPipelineRuns))))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.handleGetPipelineRun))))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/logs", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.handleListPipelineRunLogs))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/cancel", rt.requireAbilityForResource(AbilityDeploy, scopedProjectResource, rt.requireProjectAccess(AbilityDeploy, rt.projectScopedPipelines(rt.handleCancelPipelineRun))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/rerun", rt.requireAbilityForResource(AbilityDeploy, scopedProjectResource, rt.requireProjectAccess(AbilityDeploy, rt.idempotent(rt.projectScopedPipelines(rt.handleRerunPipelineRun)))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/approvals/{approval}", rt.requireAbilityForResource(AbilityDeploy, scopedProjectResource, rt.requireProjectAccess(AbilityDeploy, rt.projectScopedPipelines(rt.handleDecidePipelineApproval))))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/logs/stream", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.withStreamReauth(scopedOwnerResource, rt.handleStreamPipelineRunLogs)))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/jobs/{key}/retry", rt.requireAbilityForResource(AbilityDeploy, scopedProjectResource, rt.requireProjectAccess(AbilityDeploy, rt.idempotent(rt.projectScopedPipelines(rt.handleRetryPipelineJob)))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/jobs/{key}/cancel", rt.requireAbilityForResource(AbilityDeploy, scopedProjectResource, rt.requireProjectAccess(AbilityDeploy, rt.projectScopedPipelines(rt.handleCancelPipelineJob))))
	mux.HandleFunc("POST /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/hold", rt.requireAbilityForResource(AbilityDeploy, scopedProjectResource, rt.requireProjectAccess(AbilityDeploy, rt.projectScopedPipelines(rt.handleDecidePipelineRunHold))))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/artifacts", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.handleListPipelineRunArtifacts))))
	mux.HandleFunc("GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/artifacts/{aid}/download", rt.requireAbilityForResource(AbilityRead, scopedProjectResource, rt.requireProjectAccess(AbilityRead, rt.projectScopedPipelines(rt.handleDownloadPipelineArtifact))))
}

func scopedProjectResource(r *http.Request) string { return "project:" + r.PathValue("id") }
