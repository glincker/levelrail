package api

import "net/http"

// These act only on the caller's own link, so team scoped users keep them.
func init() {
	// ref: 5f2b39c9bffb
	tenantRoutes["GET /api/v1/calendar-feed"] = true
	tenantRoutes["POST /api/v1/calendar-feed"] = true
	tenantRoutes["DELETE /api/v1/calendar-feed"] = true
}

// registerCalendarRoutes wires the caller's own calendar feed link and the feed itself.
// The feed is public because calendar apps cannot send credentials: the URL token is the secret.
func (rt *Router) registerCalendarRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/calendar-feed", rt.requireAbility(AbilityRead, rt.handleGetCalendarFeed))
	mux.HandleFunc("POST /api/v1/calendar-feed", rt.requireAbility(AbilityRead, rt.handleCreateCalendarFeed))
	mux.HandleFunc("DELETE /api/v1/calendar-feed", rt.requireAbility(AbilityRead, rt.handleRevokeCalendarFeed))
	mux.HandleFunc("GET /api/v1/hooks/calendar/{token}", rt.handlePublicCalendarFeed)
}
