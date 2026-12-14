package api

import "net/http"

// Rows are filtered by the caller's visibility like the explorer, so tenants may call it.
func init() {
	// ref: eabe4ba23769
	tenantRoutes["GET /api/v1/costs/anomalies"] = true
}

func (rt *Router) registerCostAnomalyRoutes(mux *http.ServeMux) {
	// Apps whose daily cost is far above their trailing median, with the top driver.
	mux.HandleFunc("GET /api/v1/costs/anomalies", rt.requireAbility(AbilityRead, rt.handleCostAnomalies))
}
