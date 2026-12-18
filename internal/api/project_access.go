package api

import (
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// requireProjectAccess refuses a path-named project the caller's team scope,
// IAM or granted visibility hides, answering like an unknown id so the 404
// never reveals the project exists.
func (rt *Router) requireProjectAccess(ability string, next http.HandlerFunc) http.HandlerFunc {
	// ref: 1c55be202001
	return func(w http.ResponseWriter, r *http.Request) {
		raw := r.PathValue("id")
		refs := []resourceRef{projectRef(raw)}
		// Handlers accept a project name too; policies are written on the id,
		// so authorize the stored id and hand it to the handler.
		if p, err := rt.lookupProjectRef(r.Context(), raw); err == nil && p.ID != raw {
			refs = append(refs, projectRef(p.ID))
			r.SetPathValue("id", p.ID)
		} else if errors.Is(err, errProjectAmbiguous) {
			// A shared name answers like an unknown one, so it never confirms
			// projects the caller cannot see.
			writeError(w, http.StatusNotFound, "project not found")
			return
		} else if err != nil && !errors.Is(err, store.ErrProjectNotFound) {
			rt.internalError(w, "api: project access lookup failed", err)
			return
		}
		if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "project not found"), refs...) {
			return
		}
		next(w, r)
	}
}
