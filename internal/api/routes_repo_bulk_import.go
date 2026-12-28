package api

import "net/http"

func (rt *Router) registerRepoBulkImportRoutes(mux *http.ServeMux) {
	// ref: 847b7dde8507
	// Plan or create one app per repository, through the single-app requests.
	mux.HandleFunc("POST /api/v1/imports/repos/bulk", rt.requireAbility(AbilityWrite, rt.handleRepoBulkImport))
}
