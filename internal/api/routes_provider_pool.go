package api

import "net/http"

func (rt *Router) registerProviderPoolRoutes(mux *http.ServeMux) {
	// ref: 511e7bc31b9a
	db := cloudAuthzRef{rt: rt}
	mux.HandleFunc("GET /api/v1/cloud-accounts/{id}/machines", rt.requireCloudAccess(db, "view", cloudAccountFromPath, rt.handleListProviderMachines))
	mux.HandleFunc("GET /api/v1/cloud-accounts/{id}/machines/{mid}", rt.requireCloudAccess(db, "view", cloudMachineFromPath, rt.handleGetProviderMachine))
	mux.HandleFunc("GET /api/v1/cloud-accounts/{id}/machines/{mid}/firewall", rt.requireCloudAccess(db, "view", cloudMachineFromPath, rt.handleGetProviderFirewall))
	mux.HandleFunc("POST /api/v1/cloud-accounts/{id}/machines/{mid}/firewall/sync", rt.requireCloudAccess(db, "build", cloudMachineFromPath, rt.handleSyncProviderFirewall))
	// Adoption: a cloud account grant (build) or root, and the handlers also refuse agent and AI tokens.
	mux.HandleFunc("GET /api/v1/provider-pool/ssh-key", rt.requireAbility(AbilityRoot, rt.handleGetAdoptSSHKey))
	mux.HandleFunc("GET /api/v1/provider-pool/adoptions", rt.requireAbility(AbilityRoot, rt.handleListAdoptions))
	mux.HandleFunc("GET /api/v1/provider-pool/adoptions/{id}", rt.requireAbility(AbilityRoot, rt.handleGetAdoption))
	mux.HandleFunc("POST /api/v1/provider-pool/adoptions/{id}/cancel", rt.requireAbility(AbilityRoot, rt.handleCancelAdoption))
	mux.HandleFunc("POST /api/v1/cloud-accounts/{id}/machines/adopt", rt.requireCloudAccess(db, "build", cloudAccountFromPath, rt.handleAdoptProviderMachines))
	mux.HandleFunc("POST /api/v1/cloud-accounts/{id}/machines/{mid}/adopt", rt.requireCloudAccess(db, "build", cloudMachineFromPath, rt.handleAdoptProviderMachine))
}

func (rt *Router) registerConnectionProfileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/connection-profiles", rt.requireAbility(AbilityRead, rt.handleListConnectionProfiles))
	mux.HandleFunc("POST /api/v1/connection-profiles", rt.requireAbility(AbilityRoot, rt.handleCreateConnectionProfile))
	mux.HandleFunc("GET /api/v1/connection-profiles/export", rt.requireAbility(AbilityRoot, rt.handleExportConnectionProfiles))
	mux.HandleFunc("POST /api/v1/connection-profiles/export/sealed", rt.requireAbility(AbilityRoot, rt.handleExportSealedConnectionProfiles))
	mux.HandleFunc("POST /api/v1/connection-profiles/import", rt.requireAbility(AbilityRoot, rt.handleImportConnectionProfiles))
	mux.HandleFunc("GET /api/v1/connection-profiles/trusted-instances", rt.requireAbility(AbilityRoot, rt.handleListTrustedInstances))
	mux.HandleFunc("POST /api/v1/connection-profiles/trusted-instances", rt.requireAbility(AbilityRoot, rt.handleAddTrustedInstance))
	mux.HandleFunc("DELETE /api/v1/connection-profiles/trusted-instances/{key_id}", rt.requireAbility(AbilityRoot, rt.handleDeleteTrustedInstance))
	mux.HandleFunc("POST /api/v1/connection-profiles/{id}/claim", rt.requireAbility(AbilityRoot, rt.handleClaimProfile))
	mux.HandleFunc("POST /api/v1/nodes/{id}/release", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleReleaseNode))
	mux.HandleFunc("GET /api/v1/connection-profiles/{id}", rt.requireAbility(AbilityRead, rt.handleGetConnectionProfile))
	mux.HandleFunc("PATCH /api/v1/connection-profiles/{id}", rt.requireAbility(AbilityRoot, rt.handlePatchConnectionProfile))
	mux.HandleFunc("DELETE /api/v1/connection-profiles/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteConnectionProfile))
}
