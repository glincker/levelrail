package api

import "net/http"

// registerRequestInspectorRoutes wires the per-app request capture. Captured traffic is as
// sensitive as the app's secrets, so reading needs read:sensitive and acting write:sensitive.
func (rt *Router) registerRequestInspectorRoutes(mux *http.ServeMux) {
	// ref: a06a539528b4
	forgetCapturesOnDelete(rt.apps)
	// Capture status and the captured requests, newest first, with secret values masked.
	mux.HandleFunc("GET /api/v1/apps/{name}/request-capture", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleListRequestCapture))
	// Start a time limited, memory only capture of the requests hitting this app. Body: {"duration_seconds":900}, optional.
	mux.HandleFunc("POST /api/v1/apps/{name}/request-capture", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleStartRequestCapture))
	// Stop the capture and discard everything it holds.
	mux.HandleFunc("DELETE /api/v1/apps/{name}/request-capture", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleStopRequestCapture))
	// One captured request with masked headers, query and body.
	mux.HandleFunc("GET /api/v1/apps/{name}/request-capture/requests/{id}", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetCapturedRequest))
	// Resend one captured request, as captured but without sign-in headers by default, to the hostname of this app that received it.
	// No target can be given and redirects are not followed. 409 when the request cannot be replayed.
	mux.HandleFunc("POST /api/v1/apps/{name}/request-capture/requests/{id}/replay", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleReplayCapturedRequest))
}
