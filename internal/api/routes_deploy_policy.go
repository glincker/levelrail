package api

import "net/http"

// registerDeployPolicyRoutes wires deploy guardrail policies. Changing a
// rule set is root only because it governs every deploy in its scope.
func (rt *Router) registerDeployPolicyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/deploy-policies", rt.requireAbility(AbilityRead, rt.handleListDeployPolicies))
	mux.HandleFunc("POST /api/v1/deploy-policies/check", rt.requireAbility(AbilityRead, rt.handleCheckDeployPolicy))
	// Starting rule sets to load into the editor; nothing applies one by itself.
	mux.HandleFunc("GET /api/v1/deploy-policies/presets", rt.requireAbility(AbilityRead, rt.handlePolicyPresets))
	// Open findings of the stored rules per app the caller can read, with fixes and exceptions.
	mux.HandleFunc("GET /api/v1/deploy-policies/compliance", rt.requireAbility(AbilityRead, rt.handlePolicyCompliance))
	// Preview or apply one fix; the write itself is checked as the caller's own request.
	mux.HandleFunc("POST /api/v1/deploy-policies/fixes", rt.requireAbility(AbilityWrite, rt.handlePolicyFix))
	// Time boxed waivers of one rule for one app.
	mux.HandleFunc("GET /api/v1/deploy-policies/exceptions", rt.requireAbility(AbilityRead, rt.handleListPolicyExceptions))
	mux.HandleFunc("POST /api/v1/deploy-policies/exceptions", rt.requireAbility(AbilityRoot, rt.handleAddPolicyException))
	mux.HandleFunc("DELETE /api/v1/deploy-policies/exceptions/{id}", rt.requireAbility(AbilityRoot, rt.handleDeletePolicyException))
	mux.HandleFunc("GET /api/v1/deploy-policies/signers", rt.requireAbility(AbilityRead, rt.handleListTrustedSigners))
	mux.HandleFunc("POST /api/v1/deploy-policies/signers", rt.requireAbility(AbilityRoot, rt.handleAddTrustedSigner))
	mux.HandleFunc("DELETE /api/v1/deploy-policies/signers", rt.requireAbility(AbilityRoot, rt.handleRemoveTrustedSigner))
	mux.HandleFunc("POST /api/v1/deploy-policies/signers/test", rt.requireAbility(AbilityRoot, rt.handleTestTrustedSigners))
	mux.HandleFunc("PUT /api/v1/deploy-policies/{scope}/{id}", rt.requireAbility(AbilityRoot, rt.handleSetDeployPolicy))
	mux.HandleFunc("DELETE /api/v1/deploy-policies/{scope}/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteDeployPolicy))
}
