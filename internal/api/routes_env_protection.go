package api

import "net/http"

func (rt *Router) registerEnvProtectionRoutes(mux *http.ServeMux) {
	// Step-up is session only (handlers refuse tokens and session links);
	// AbilityRead just requires a signed-in caller.
	mux.HandleFunc("GET /api/v1/auth/step-up", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleStepUpOptions))
	mux.HandleFunc("POST /api/v1/auth/step-up", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleStepUp))
	mux.HandleFunc("POST /api/v1/auth/step-up/passkey/begin", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleStepUpPasskeyBegin))
	mux.HandleFunc("POST /api/v1/auth/step-up/passkey/finish", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleStepUpPasskeyFinish))

	// Reveal and full export need read:sensitive plus a step-up (or the
	// allow policy); the handlers enforce the rest and audit every value read.
	mux.HandleFunc("POST /api/v1/apps/{name}/env/reveal", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleRevealEnv))
	mux.HandleFunc("POST /api/v1/apps/{name}/secrets/{key}/reveal", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleRevealSecret))
	mux.HandleFunc("POST /api/v1/apps/{name}/env/export", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleExportEnvRevealed))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/bound", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListBoundEnv))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/export", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleExportEnvRedacted))

	// Batch set and unset merged in one transaction; the CLI uses this instead of a full-spec PUT.
	mux.HandleFunc("PUT /api/v1/apps/{name}/env", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePutAppEnv))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/settings", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetEnvSettings))
	mux.HandleFunc("PUT /api/v1/apps/{name}/env/settings", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handlePutEnvSettings))
	mux.HandleFunc("POST /api/v1/apps/{name}/env/{key}/convert-to-secret", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleConvertEnvToSecret))

	mux.HandleFunc("GET /api/v1/apps/{name}/env/notes", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListEnvNotes))
	mux.HandleFunc("PUT /api/v1/apps/{name}/env/notes/{key}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePutEnvNote))

	mux.HandleFunc("POST /api/v1/apps/{name}/env/scan", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleScanEnvValues))
	// Clones with the app's git credential, so it takes write like the value scan above.
	mux.HandleFunc("POST /api/v1/apps/{name}/env/code-scan", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleScanEnvCode))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/app-refs", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppRefs))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/check", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleCheckEnv))
	mux.HandleFunc("POST /api/v1/apps/{name}/env/check/fix", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleFixEnv))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/contract", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetEnvContract))
	mux.HandleFunc("PUT /api/v1/apps/{name}/env/contract", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handlePutEnvContract))
	mux.HandleFunc("POST /api/v1/apps/{name}/env/contract/check", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleCheckEnvContract))
	mux.HandleFunc("GET /api/v1/apps/{name}/env-diff", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleEnvDiff))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/history", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListEnvHistory))
	// Revisions list variable names and diff them; a read token is refused because the names can themselves be sensitive.
	mux.HandleFunc("GET /api/v1/apps/{name}/env/revisions", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleListEnvRevisions))
	mux.HandleFunc("GET /api/v1/apps/{name}/env/revisions/diff", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleDiffEnvRevisions))
	// Restore needs the same ability as any env write.
	mux.HandleFunc("POST /api/v1/apps/{name}/env/revisions/{rev}/restore", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleRestoreEnvRevision))
	// Plain edits need write; secret, convert and vault parts additionally check write:sensitive in the handler.
	mux.HandleFunc("POST /api/v1/apps/{name}/env/apply", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleApplyEnvPlan))
	mux.HandleFunc("GET /api/v1/databases/{name}/links", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListDatabaseLinks))
	mux.HandleFunc("POST /api/v1/databases/{name}/links", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleConnectDatabaseApp))
	mux.HandleFunc("GET /api/v1/databases/{name}/links/login", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handlePlanDatabaseLinkLogin))
	mux.HandleFunc("POST /api/v1/databases/{name}/links/login", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleSetDatabaseLinkLogin))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/links/login", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleUndoDatabaseLinkLogin))
}
