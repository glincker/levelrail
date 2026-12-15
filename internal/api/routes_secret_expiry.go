package api

import "net/http"

// registerSecretExpiryRoutes serves expiry metadata only, never a value: the set is a plain write, the cross-app list is root like the stale report.
func (rt *Router) registerSecretExpiryRoutes(mux *http.ServeMux) {
	// ref: 4e0a95c2d716
	// Sets or clears the optional expiry date of one app secret.
	mux.HandleFunc("PUT /api/v1/apps/{name}/secrets/{key}/expiry", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetSecretExpiry))
	// Lists app secrets expiring within the warning window, names and dates only.
	mux.HandleFunc("GET /api/v1/secrets/expiring", rt.requireAbility(AbilityRoot, rt.handleListExpiringSecrets))
}
