package api

import "net/http"

func (rt *Router) registerSupplyChainRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/settings/supply-chain", rt.requireAbility(AbilityRead, rt.handleGetSupplyChainDefault))
	mux.HandleFunc("PUT /api/v1/settings/supply-chain", rt.requireAbility(AbilityRoot, rt.handlePutSupplyChainDefault))
	mux.HandleFunc("GET /api/v1/supply-chain/search", rt.requireAbility(AbilityRead, rt.handleSearchSupplyChain))
	mux.HandleFunc("GET /api/v1/apps/{name}/supply-chain", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetSupplyChain))
	mux.HandleFunc("PUT /api/v1/apps/{name}/supply-chain", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePutSupplyChain))
	mux.HandleFunc("POST /api/v1/apps/{name}/supply-chain/override", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSupplyChainOverride))
	mux.HandleFunc("GET /api/v1/apps/{name}/builds/{id}/attestation", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetBuildAttestation))
	mux.HandleFunc("GET /api/v1/projects/{id}/supply-chain-policy", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProjectScanPolicy)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/supply-chain-policy", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handlePutProjectScanPolicy)))
	mux.HandleFunc("GET /api/v1/apps/{name}/supply-chain/exceptions", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListScanExceptions))
	mux.HandleFunc("GET /api/v1/apps/{name}/supply-chain/vex", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleScanExceptionsVEX))
	mux.HandleFunc("POST /api/v1/apps/{name}/supply-chain/exceptions", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleCreateScanException))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/supply-chain/exceptions/{id}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeleteScanException))
	mux.HandleFunc("GET /api/v1/apps/{name}/deployments/{id}/sbom", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetSBOM))
	mux.HandleFunc("GET /api/v1/apps/{name}/deployments/{id}/vulnerabilities", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetVulnerabilities))
	mux.HandleFunc("POST /api/v1/apps/{name}/deployments/{id}/scan", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleScanDeployment))
}
