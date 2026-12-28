package api

import "net/http"

func (rt *Router) registerCommitterNotifyRoutes(mux *http.ServeMux) {
	// ref: 6ffd1fdf36fb
	// Mail the pusher when their deploy fails. Off by default.
	mux.HandleFunc("GET /api/v1/apps/{name}/committer-notify", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetCommitterNotify))
	mux.HandleFunc("PUT /api/v1/apps/{name}/committer-notify", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePutCommitterNotify))
}
