package api

import "net/http"

// One move is read at /progress: a bare {id} would overlap GET /api/v1/domains/{domain}/verify in the mux.
// Moving every app to a new domain. Start, resume and undo also check the caller's rights on each app.
func (rt *Router) registerDomainMoveRoutes(mux *http.ServeMux) {
	// ref: 17a4fdfe9ec9
	mux.HandleFunc("POST /api/v1/domains/moves/plan", rt.requireAbility(AbilityWrite, rt.handlePlanDomainMove))
	mux.HandleFunc("POST /api/v1/domains/moves", rt.requireAbility(AbilityWrite, rt.handleStartDomainMove))
	mux.HandleFunc("GET /api/v1/domains/moves", rt.requireAbility(AbilityRead, rt.handleListDomainMoves))
	mux.HandleFunc("GET /api/v1/domains/moves/{id}/progress", rt.requireAbility(AbilityRead, rt.handleGetDomainMove))
	mux.HandleFunc("POST /api/v1/domains/moves/{id}/resume", rt.requireAbility(AbilityWrite, rt.handleResumeDomainMove))
	mux.HandleFunc("POST /api/v1/domains/moves/{id}/undo", rt.requireAbility(AbilityWrite, rt.handleUndoDomainMove))
}
