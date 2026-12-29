package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/supplychain"
)

// handleScanExceptionsVEX returns the app's scan exceptions as a VEX document.
func (rt *Router) handleScanExceptionsVEX(w http.ResponseWriter, r *http.Request) {
	// ref: 44b8002c6e4e
	if !rt.supplyChainReady(w, r) {
		return
	}
	app := r.PathValue("name")
	list, err := rt.supplyChain.Exceptions(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: list scan exceptions failed", err)
		return
	}
	q := r.URL.Query()
	doc, err := supplychain.BuildVEX(app, q.Get("product"), q.Get("status"), list, time.Now())
	if err != nil {
		rt.writeSupplyChainError(w, err, "api: build vex document failed", app)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}
