package api

import "net/http"

// registerAppEmailRoutes registers an app's sending provider routes. Attach, detach
// and test hand out or use an instance credential, so they need AbilityRoot.
func (rt *Router) registerAppEmailRoutes(mux *http.ServeMux) {
	// ref: 874b11554385
	mux.HandleFunc("GET /api/v1/apps/{name}/email", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppEmail))
	mux.HandleFunc("PUT /api/v1/apps/{name}/email", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.requireAccountRoot(rt.handleAttachAppEmail)))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/email", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.requireAccountRoot(rt.handleDetachAppEmail)))
	mux.HandleFunc("POST /api/v1/apps/{name}/email/test", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.requireAccountRoot(rt.handleTestAppEmail)))

	// Opens an app whose install kept it behind the sign-in until its first administrator exists.
	// AbilityDeploy, the tier that installed it; a gate an administrator set is refused.
	mux.HandleFunc("POST /api/v1/apps/{name}/setup-hold/release", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleReleaseSetupHold))
}

// requireAccountRoot stops an IAM Allow on one app from handing out the instance credential.
func (rt *Router) requireAccountRoot(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !rt.callerIsRoot(r) {
			writeError(w, http.StatusForbidden, "this action needs a root account")
			return
		}
		next(w, r)
	}
}
