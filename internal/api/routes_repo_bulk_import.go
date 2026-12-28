package api

import "net/http"

func (rt *Router) registerRepoBulkImportRoutes(mux *http.ServeMux) {
	// Plan or create one app per repository, through the single-app requests.
	mux.HandleFunc("POST /api/v1/imports/repos/bulk", rt.requireAbility(AbilityWrite, rt.handleRepoBulkImport))
}
