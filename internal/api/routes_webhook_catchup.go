package api

import "net/http"

// registerWebhookCatchupRoutes wires what a webhook missed and how to send it; abilities match the sibling webhook routes.
func (rt *Router) registerWebhookCatchupRoutes(mux *http.ServeMux) {
	// ref: 28a78888fa95
	mux.HandleFunc("GET /api/v1/status-page/webhooks/{id}/missed", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleGetStatusWebhookBacklog))
	mux.HandleFunc("POST /api/v1/status-page/webhooks/{id}/catch-up", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleCatchUpStatusWebhook))
	mux.HandleFunc("POST /api/v1/storage/buckets/{id}/webhooks/{webhookId}/resend-failed", rt.requireAbility(AbilityWrite, rt.handleResendFailedBucketWebhook))
	mux.HandleFunc("GET /api/v1/event-webhook-intake", rt.requireAbility(AbilityRoot, rt.handleGetEventWebhookIntake))
}
