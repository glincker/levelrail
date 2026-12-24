package api

import "net/http"

// registerExternalAppRoutes registers stacks another tool runs. Root like adoption: they are the host's own containers.
func (rt *Router) registerExternalAppRoutes(mux *http.ServeMux) {
	// Lists external apps with the live state of their containers.
	mux.HandleFunc("GET /api/v1/external-apps", rt.requireAbility(AbilityRoot, rt.handleListExternalApps))
	// Returns one external app.
	mux.HandleFunc("GET /api/v1/external-apps/{name}", rt.requireAbility(AbilityRoot, rt.handleGetExternalApp))
	// Returns recent output of one container of the app.
	mux.HandleFunc("GET /api/v1/external-apps/{name}/logs", rt.requireAbility(AbilityRoot, rt.handleExternalAppLogs))
	// Starts the app's stopped containers. Nothing is created.
	mux.HandleFunc("POST /api/v1/external-apps/{name}/start", rt.requireAbility(AbilityRoot, rt.handleStartExternalApp))
	// Stops the app's running containers. Nothing is removed.
	mux.HandleFunc("POST /api/v1/external-apps/{name}/stop", rt.requireAbility(AbilityRoot, rt.handleStopExternalApp))
	// Stops and starts the running containers again. Nothing is recreated.
	mux.HandleFunc("POST /api/v1/external-apps/{name}/restart", rt.requireAbility(AbilityRoot, rt.handleRestartExternalApp))
	// Lists the app's named volumes with their recent backups.
	mux.HandleFunc("GET /api/v1/external-apps/{name}/volumes", rt.requireAbility(AbilityRoot, rt.handleListExternalAppVolumes))
	// Copies one named volume to a backup target. The volume is only read.
	mux.HandleFunc("POST /api/v1/external-apps/{name}/volumes/{volume}/backups", rt.requireAbility(AbilityRoot, rt.handleBackupExternalAppVolume))
	// Downloads one finished volume backup.
	mux.HandleFunc("GET /api/v1/external-apps/{name}/volumes/{volume}/backups/{historyId}/download", rt.requireAbility(AbilityRoot, rt.handleDownloadExternalAppBackup))
	// Files the app under a project, or under none.
	mux.HandleFunc("PUT /api/v1/external-apps/{name}/project", rt.requireAbility(AbilityRoot, rt.handleSetExternalAppProject))
	// Forgets the app. Its containers keep running.
	mux.HandleFunc("DELETE /api/v1/external-apps/{name}", rt.requireAbility(AbilityRoot, rt.handleReleaseExternalApp))
}
