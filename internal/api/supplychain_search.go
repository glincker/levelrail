package api

import (
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/supplychain"
)

// handleSearchSupplyChain handles GET /api/v1/supply-chain/search: which running
// apps the caller can read contain a package or an advisory.
func (rt *Router) handleSearchSupplyChain(w http.ResponseWriter, r *http.Request) {
	// ref: 912823f5dec0
	if rt.supplyChain == nil {
		writeError(w, http.StatusNotImplemented, "supply chain features are not configured")
		return
	}
	params := r.URL.Query()
	q := supplychain.SearchQuery{Term: params.Get("q"), Kind: params.Get("kind"), Version: params.Get("version")}
	if raw := params.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		q.Limit = n
	}
	visible, err := rt.visibleAppNames(r)
	if err != nil {
		rt.internalError(w, "api: search supply chain: visibility", err)
		return
	}
	q.Visible = visible
	res, err := rt.supplyChain.Search(r.Context(), q)
	if err != nil {
		rt.writeSupplyChainError(w, err, "api: search supply chain failed", "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
