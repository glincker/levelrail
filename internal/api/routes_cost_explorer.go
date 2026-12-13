package api

import "net/http"

// Explore filters rows by the caller's visibility like the usage report, so
// tenants may call it. Budgets span the whole instance and stay closed to them.
func init() {
	tenantRoutes["GET /api/v1/costs/explore"] = true
	tenantRoutes["GET /api/v1/costs/monthly"] = true
	tenantRoutes["GET /api/v1/costs/export"] = true
}

func (rt *Router) registerCostExplorerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/costs/explore", rt.requireAbility(AbilityRead, rt.handleCostExplore))
	// Chargeback rows per app, project or tag for a period, JSON or CSV.
	mux.HandleFunc("GET /api/v1/costs/export", rt.requireAbility(AbilityRead, rt.handleCostExport))
	mux.HandleFunc("GET /api/v1/costs/monthly", rt.requireAbility(AbilityRead, rt.handleCostMonthly))
	mux.HandleFunc("GET /api/v1/costs/app-caps", rt.requireAbility(AbilityRead, rt.handleListSpendCaps))
	mux.HandleFunc("GET /api/v1/costs/budgets", rt.requireAbility(AbilityRead, rt.handleListCostBudgets))
	mux.HandleFunc("POST /api/v1/costs/budgets", rt.requireAbility(AbilityRoot, rt.handleCreateCostBudget))
	mux.HandleFunc("PUT /api/v1/costs/budgets/{id}", rt.requireAbility(AbilityRoot, rt.handleUpdateCostBudget))
	mux.HandleFunc("DELETE /api/v1/costs/budgets/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteCostBudget))
}
