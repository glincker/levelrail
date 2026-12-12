package api

import "net/http"

func (rt *Router) registerUnusedReportRoutes(mux *http.ServeMux) {
	// ref: 1ca42f8bec92
	// Read only report of stopped apps, unreferenced secret names and dead domains.
	mux.HandleFunc("GET /api/v1/unused-report", rt.requireAbility(AbilityRead, rt.handleUnusedReport))
}
