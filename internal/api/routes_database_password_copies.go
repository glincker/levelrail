package api

import "net/http"

// registerDatabasePasswordCopyRoutes serves the search a rotation starts with. It needs the rights of the
// rotation, and it is a POST because it takes a password proof and leaves an audit row.
func (rt *Router) registerDatabasePasswordCopyRoutes(mux *http.ServeMux) {
	// ref: e0cbe57f0541
	// Lists apps that hold a copy of the owner password, names only.
	mux.HandleFunc("POST /api/v1/databases/{name}/password-rotation/copies", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleFindDatabasePasswordCopies))
}
