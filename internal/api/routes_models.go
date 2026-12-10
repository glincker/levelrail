package api

import "net/http"

// registerModelRoutes registers the AI model and GPU routes. Reads are
// AbilityRead; create, key creation and rotation and HuggingFace token writes touch
// credentials so they are AbilityWriteSensitive; delete and restart are
// AbilityWrite.
func (rt *Router) registerModelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/models", rt.requireAbility(AbilityRead, rt.handleListModels))
	mux.HandleFunc("POST /api/v1/models", rt.requireAbility(AbilityWriteSensitive, rt.handleCreateModel))
	mux.HandleFunc("GET /api/v1/models/{name}", rt.requireAbilityForResource(AbilityRead, modelResourceFromPath, rt.handleGetModel))
	mux.HandleFunc("DELETE /api/v1/models/{name}", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleDeleteModel))
	mux.HandleFunc("POST /api/v1/models/{name}/restart", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleRestartModel))
	mux.HandleFunc("PUT /api/v1/models/{name}/residency", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleSetModelResidency))
	mux.HandleFunc("PUT /api/v1/models/{name}/swap-group", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleSetModelSwapGroup))
	mux.HandleFunc("POST /api/v1/models/{name}/wake", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleWakeModel))
	mux.HandleFunc("POST /api/v1/models/{name}/sleep", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleSleepModel))
	mux.HandleFunc("POST /api/v1/models/{name}/api-key", rt.requireAbilityForResource(AbilityWriteSensitive, modelResourceFromPath, rt.handleRotateModelAPIKey))
	mux.HandleFunc("GET /api/v1/models/{name}/keys", rt.requireAbilityForResource(AbilityRead, modelResourceFromPath, rt.handleListModelKeys))
	mux.HandleFunc("POST /api/v1/models/{name}/keys", rt.requireAbilityForResource(AbilityWriteSensitive, modelResourceFromPath, rt.handleCreateModelKey))
	mux.HandleFunc("DELETE /api/v1/models/{name}/keys/{id}", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleRevokeModelKey))
	mux.HandleFunc("POST /api/v1/models/{name}/keys/{id}/rotate", rt.requireAbilityForResource(AbilityWriteSensitive, modelResourceFromPath, rt.handleRotateModelKey))
	mux.HandleFunc("GET /api/v1/models/{name}/usage", rt.requireAbilityForResource(AbilityRead, modelResourceFromPath, rt.handleModelUsage))
	mux.HandleFunc("GET /api/v1/models/{name}/engine-metrics", rt.requireAbilityForResource(AbilityRead, modelResourceFromPath, rt.handleModelEngineMetrics))
	mux.HandleFunc("GET /api/v1/models/{name}/fit", rt.requireAbilityForResource(AbilityRead, modelResourceFromPath, rt.handleModelFit))
	mux.HandleFunc("PUT /api/v1/models/{name}/hf-token", rt.requireAbilityForResource(AbilityWriteSensitive, modelResourceFromPath, rt.handleSetModelHFToken))
	mux.HandleFunc("GET /api/v1/models/{name}/logs", rt.requireAbilityForResource(AbilityRead, modelResourceFromPath, rt.handleQueryModelLogs))
	mux.HandleFunc("GET /api/v1/models/{name}/logs/stream", rt.requireAbilityForResource(AbilityRead, modelResourceFromPath, rt.withStreamReauth(modelResourceFromPath, rt.handleLiveModelLogStream)))
	mux.HandleFunc("POST /api/v1/models/fit", rt.requireAbility(AbilityRead, rt.handleModelFitCheck))
	mux.HandleFunc("POST /api/v1/models/preflight", rt.requireAbility(AbilityRead, rt.handleModelPreflight))
	mux.HandleFunc("GET /api/v1/model-catalog", rt.requireAbility(AbilityRead, rt.handleModelCatalog))
	mux.HandleFunc("POST /api/v1/models/{name}/benchmark", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleModelBenchmark))
	mux.HandleFunc("GET /api/v1/model-cache", rt.requireAbility(AbilityRead, rt.handleListModelCache))
	mux.HandleFunc("POST /api/v1/model-cache/prune", rt.requireAbility(AbilityRoot, rt.handlePruneModelCache))
	mux.HandleFunc("POST /api/v1/model-endpoints/test", rt.requireAbility(AbilityWrite, rt.handleTestEndpointInput))
	mux.HandleFunc("POST /api/v1/models/{name}/endpoint/test", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleTestEndpoint))
	mux.HandleFunc("PUT /api/v1/models/{name}/endpoint/routing", rt.requireAbilityForResource(AbilityWrite, modelResourceFromPath, rt.handleSetEndpointRouting))
	mux.HandleFunc("PUT /api/v1/models/{name}/endpoint/credential", rt.requireAbilityForResource(AbilityWriteSensitive, modelResourceFromPath, rt.handleSetEndpointCredential))
	mux.HandleFunc("GET /api/v1/gpus", rt.requireAbility(AbilityRead, rt.handleListGPUNodes))
	mux.HandleFunc("GET /api/v1/apps/{name}/models", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppModels))
	mux.HandleFunc("POST /api/v1/apps/{name}/models", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleAttachAppModel))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/models/{model}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDetachAppModel))
}
