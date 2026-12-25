package api

import "net/http"

// registerAfterRestoreRoutes registers the review of containers a restored database does not know.
// They belong to no app this database knows, so there is no resource to scope by: root only, and the
// handlers refuse agent tokens and anyone who is not an instance admin.
func (rt *Router) registerAfterRestoreRoutes(mux *http.ServeMux) {
	// ref: 768b86320099
	mux.HandleFunc("GET /api/v1/system/after-restore", rt.requireAbility(AbilityRoot, rt.handleGetAfterRestore))
	mux.HandleFunc("POST /api/v1/system/after-restore/keep", rt.requireAbility(AbilityRoot, rt.handleKeepAfterRestore))
	mux.HandleFunc("POST /api/v1/system/after-restore/containers/{name}/remove", rt.requireAbility(AbilityRoot, rt.handleRemoveAfterRestore))
	mux.HandleFunc("POST /api/v1/system/after-restore/done", rt.requireAbility(AbilityRoot, rt.handleFinishAfterRestore))
}
