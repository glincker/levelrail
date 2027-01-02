package api

import "net/http"

func (rt *Router) registerPlatformReceiptRoutes(mux *http.ServeMux) {
	// ref: 78c89b56c213
	// Measured summary of what the platform did on its own over the last days.
	mux.HandleFunc("GET /api/v1/platform-receipt", rt.requireAbility(AbilityRead, rt.handleGetPlatformReceipt))
}
