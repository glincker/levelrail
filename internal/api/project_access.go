package api

import "net/http"

// requireProjectAccess refuses a path-named project the caller's team scope,
// IAM or granted visibility hides, answering like an unknown id so the 404
// never reveals the project exists.
func (rt *Router) requireProjectAccess(ability string, next http.HandlerFunc) http.HandlerFunc {
	// ref: 1c55be202001
	return func(w http.ResponseWriter, r *http.Request) {
		if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "project not found"), projectRef(r.PathValue("id"))) {
			return
		}
		next(w, r)
	}
}
