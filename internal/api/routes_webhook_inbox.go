package api

import "net/http"

func (rt *Router) registerWebhookInboxRoutes(mux *http.ServeMux) {
	// ref: fac891f28ed6
	mux.HandleFunc("GET /api/v1/apps/{name}/inbox", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListWebhookInboxHooks))
	mux.HandleFunc("POST /api/v1/apps/{name}/inbox", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleCreateWebhookInboxHook))
	mux.HandleFunc("PUT /api/v1/apps/{name}/inbox/{id}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleUpdateWebhookInboxHook))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/inbox/{id}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeleteWebhookInboxHook))
	mux.HandleFunc("GET /api/v1/apps/{name}/inbox/{id}/deliveries", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListWebhookInboxDeliveries))
	mux.HandleFunc("GET /api/v1/apps/{name}/inbox/{id}/deliveries/{delivery}", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetWebhookInboxDelivery))
	mux.HandleFunc("POST /api/v1/apps/{name}/inbox/{id}/deliveries/{delivery}/replay", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleReplayWebhookInboxDelivery))
	mux.HandleFunc("POST /api/v1/apps/{name}/inbox/{id}/test", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleTestWebhookInboxHook))
	// Public: the address token plus the sender's signature authenticate it.
	mux.HandleFunc("POST /api/v1/hooks/inbox/{id}/{token}", rt.handleWebhookInboxIntake)
}
