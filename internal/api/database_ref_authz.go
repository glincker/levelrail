package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
)

// authorizeDatabaseRefs checks the caller may see each named database, answering
// like an unknown database, then applies agent limits for appName ("" for a new app).
// It writes the response itself.
func (rt *Router) authorizeDatabaseRefs(w http.ResponseWriter, r *http.Request, appName string, names ...string) bool {
	denied, err := rt.firstDeniedRef(r, AbilityRead, databaseRefs(names))
	if err != nil {
		rt.internalError(w, "api: database ref authz", err)
		return false
	}
	if denied != nil {
		writeError(w, http.StatusBadRequest, "unknown database")
		return false
	}
	added, err := rt.newExternalDatabaseRefs(r.Context(), appName, names)
	if err != nil {
		rt.internalError(w, "api: database ref authz: read app references", err)
		return false
	}
	return rt.authorizeAgentTargets(w, r, refKindDatabase, AbilityWrite, added...)
}

// authorizeSpecDatabaseRefs applies authorizeDatabaseRefs to every database a
// spec's { from: ... } env vars reference.
func (rt *Router) authorizeSpecDatabaseRefs(w http.ResponseWriter, r *http.Request, appName string, services map[string]spec.Service) bool {
	names := deploy.DatabaseRefs(services)
	return rt.refusePassDatabaseRefs(w, r, appName, names) && rt.authorizeDatabaseRefs(w, r, appName, names...)
}
