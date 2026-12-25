package api

import "net/http"

// registerMailDeliveryRoutes wires the explained queue and its two actions. No
// app is named in the paths, so the handlers check the mail app themselves and
// refuse agent tokens.
func (rt *Router) registerMailDeliveryRoutes(mux *http.ServeMux) {
	// ref: 262b74fcea27
	mux.HandleFunc("GET /api/v1/mail/delivery", rt.requireAbility(AbilityReadSensitive, rt.handleMailDelivery))
	// Write ability: the check opens a connection to a receiving mail server.
	mux.HandleFunc("POST /api/v1/mail/delivery/check", rt.requireAbility(AbilityWriteSensitive, rt.handleMailDeliveryCheck))
	mux.HandleFunc("POST /api/v1/mail/queue/retry", rt.requireAbility(AbilityWriteSensitive, rt.handleMailQueueRetry))
	mux.HandleFunc("POST /api/v1/mail/queue/drop", rt.requireAbility(AbilityWriteSensitive, rt.handleMailQueueDrop))
}
