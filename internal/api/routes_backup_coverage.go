package api

import "net/http"

// registerBackupCoverageRoutes wires the coverage and readiness views,
// one-click protect-all and orphaned data. All are instance wide, so they stay closed to members of
// non-default teams.
func (rt *Router) registerBackupCoverageRoutes(mux *http.ServeMux) {
	rt.registerOfflineDriveRoutes(mux)
	mux.HandleFunc("GET /api/v1/backups/coverage", rt.requireAbility(AbilityRead, rt.handleBackupCoverage))
	mux.HandleFunc("GET /api/v1/control-plane/runbook", rt.requireAbility(AbilityRead, rt.handleDRRunbook))
	mux.HandleFunc("GET /api/v1/backups/posture", rt.requireAbility(AbilityRead, rt.handleBackupPosture))
	mux.HandleFunc("GET /api/v1/backups/readiness", rt.requireAbility(AbilityRead, rt.handleBackupReadiness))
	mux.HandleFunc("GET /api/v1/backups/protect/plan", rt.requireAbility(AbilityRead, rt.handlePlanBackupProtect))
	// Deploy opens the route only: every item is authorized again by the request it sends as the caller.
	mux.HandleFunc("POST /api/v1/backups/protect", rt.requireAbility(AbilityDeploy, rt.handleApplyBackupProtect))
	mux.HandleFunc("POST /api/v1/backups/protect-all", rt.requireAbility(AbilityWriteSensitive, rt.handleProtectAll))
	mux.HandleFunc("POST /api/v1/backups/encryption-key/ack", rt.requireAbility(AbilityWriteSensitive, rt.handleAckBackupEncryptionKey))
	mux.HandleFunc("GET /api/v1/storage/orphans", rt.requireAbility(AbilityRead, rt.handleListStorageOrphans))
	mux.HandleFunc("DELETE /api/v1/storage/orphans/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleReclaimStorageOrphan))
	// Object keys name apps and databases across the instance, so the storage check is root only.
	mux.HandleFunc("GET /api/v1/backup-targets/{id}/storage-check", rt.requireAbility(AbilityRoot, rt.handleGetStorageCheck))
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/storage-check", rt.requireAbility(AbilityRoot, rt.handleStartStorageCheck))
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/storage-check/clean", rt.requireAbility(AbilityRoot, rt.handleCleanStorageCheck))
	mux.HandleFunc("GET /api/v1/backup-targets/{id}/forecast", rt.requireAbility(AbilityRoot, rt.handleBackupTargetForecast))
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/retention-plan", rt.requireAbility(AbilityRoot, rt.handleTargetRetentionPlan))
	// Server configuration snapshots. Root only: they read and write files of this server.
	mux.HandleFunc("GET /api/v1/host-config/snapshots", rt.requireAbility(AbilityRoot, rt.handleListHostConfigSnapshots))
	mux.HandleFunc("POST /api/v1/host-config/snapshots", rt.requireAbility(AbilityRoot, rt.handleCaptureHostConfig))
	mux.HandleFunc("GET /api/v1/host-config/snapshots/{id}/files", rt.requireAbility(AbilityRoot, rt.handleListHostConfigFiles))
	mux.HandleFunc("GET /api/v1/host-config/snapshots/{id}/preview", rt.requireAbility(AbilityRoot, rt.handlePreviewHostConfigRestore))
	mux.HandleFunc("POST /api/v1/host-config/snapshots/{id}/restore", rt.requireAbility(AbilityRoot, rt.handleRestoreHostConfigFile))
}
