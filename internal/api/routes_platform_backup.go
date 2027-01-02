package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/dbauthz"
)

// registerBackupRoutes registers the databases, backups, restore and usage routes.
func (rt *Router) registerBackupRoutes(mux *http.ServeMux) {
	// Backup history and manual trigger, per database. Trigger needs
	// AbilityWriteSensitive: it starts real work against a live bucket
	// using a previously-stored credential, the same sensitivity class
	// creating or deleting the backup target itself already carries.
	// History listing is ordinary AbilityRead.
	mux.HandleFunc("POST /api/v1/databases/{name}/backups", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.idempotent(rt.handleTriggerBackup)))
	mux.HandleFunc("GET /api/v1/databases/{name}/backups", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListBackupHistory))
	// Restore test: newest backup into a throwaway container, result kept in the drill history.
	mux.HandleFunc("POST /api/v1/databases/{name}/restore-test", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleStartDatabaseRestoreTest))
	mux.HandleFunc("GET /api/v1/databases/{name}/restore-test", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetDatabaseRestoreTest))
	// Rehearse a major upgrade on a throwaway copy of the newest backup; the database is not touched.
	mux.HandleFunc("POST /api/v1/databases/{name}/upgrade-rehearsal", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleStartUpgradeRehearsal(rt.upgradeRehearsals)))
	// Latest upgrade rehearsal of a database since the control plane started.
	mux.HandleFunc("GET /api/v1/databases/{name}/upgrade-rehearsal", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetUpgradeRehearsal(rt.upgradeRehearsals)))
	// Stop a running upgrade rehearsal and destroy its copy.
	mux.HandleFunc("DELETE /api/v1/databases/{name}/upgrade-rehearsal", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleCancelUpgradeRehearsal(rt.upgradeRehearsals)))
	// Restore drill cadence of one database.
	mux.HandleFunc("GET /api/v1/databases/{name}/drill-schedule", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetDatabaseDrillSchedule))
	// Set the unattended restore drill cadence of one database.
	mux.HandleFunc("PUT /api/v1/databases/{name}/drill-schedule", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleSetDatabaseDrillSchedule))
	// Kept restore drill results of one database, newest first.
	// The assertion is SQL run against a restored copy, so it sits behind the query and write gates.
	mux.HandleFunc("GET /api/v1/databases/{name}/drill-assertion", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleGetDrillAssertion))
	mux.HandleFunc("PUT /api/v1/databases/{name}/drill-assertion", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleSetDrillAssertion))
	mux.HandleFunc("GET /api/v1/databases/{name}/drills", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListDatabaseDrills))
	// Restore preview: read-only size, age, target and overwrite scope of one restore.
	mux.HandleFunc("GET /api/v1/databases/{name}/restore-preview", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleDatabaseRestorePreview))

	// Integration catalog with per card status for one database: a read of registry data and export status.
	mux.HandleFunc("GET /api/v1/databases/{name}/integrations", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListDatabaseIntegrations))

	// Instance-wide backup history across every database and app volume,
	// the aggregated counterpart of the per-resource routes above and
	// below: ordinary AbilityRead, same tier as those, since this is only
	// ever a merged read of history metadata already visible per-resource.
	mux.HandleFunc("GET /api/v1/backups", rt.requireAbility(AbilityRead, rt.handleListAllBackups))
	mux.HandleFunc("GET /api/v1/usage/summary", rt.requireAbility(AbilityRead, rt.handleUsageSummary))
	mux.HandleFunc("GET /api/v1/storage/volume-usage", rt.requireAbility(AbilityRead, rt.handleVolumeUsage))

	// Backup download streams the dump bytes: AbilityReadSensitive, since it is a read but exposes a
	// full database. Not AbilityRoot: unlike restore it destroys nothing.
	mux.HandleFunc("GET /api/v1/databases/{name}/backups/{historyId}/download", rt.requireAbilityForResource(AbilityReadSensitive, databaseResourceFromPath, rt.handleDownloadBackup))

	// Delete one specific archived backup on demand, rather than waiting
	// for retention (BackupRetain/BackupRetainDays above) to age it out.
	// AbilityWriteSensitive, matching the manual trigger route above: this
	// destroys a real stored artifact, the same sensitivity class as
	// triggering a backup or deleting the backup target itself, not the
	// AbilityRoot tier restore below uses, since nothing here touches a
	// live database's own data. See handleDeleteBackup's own doc comment.
	mux.HandleFunc("DELETE /api/v1/databases/{name}/backups/{historyId}", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleDeleteBackup))
	mux.HandleFunc("PUT /api/v1/databases/{name}/backups/{historyId}/pin", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handlePinBackup))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/backups/{historyId}/pin", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleUnpinBackup))

	// Backup verification: re-download a succeeded backup and confirm it
	// is still intact (checksum, size, and a lightweight structural
	// check), without ever attempting a live restore. AbilityWriteSensitive
	// for the trigger, matching the manual backup trigger route above
	// exactly (see handleVerifyBackup's own doc comment for why); listing
	// past attempts is ordinary AbilityRead, matching history listing
	// above.
	mux.HandleFunc("POST /api/v1/databases/{name}/backups/{historyId}/verify", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleVerifyBackup))
	mux.HandleFunc("GET /api/v1/databases/{name}/backups/{historyId}/verifications", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListBackupVerifications))

	// Scheduled backup config: AbilityWriteSensitive, it decides where unattended backups go.
	// No GET: handleGetDatabase already returns these fields.
	mux.HandleFunc("PUT /api/v1/databases/{name}/backup-schedule", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleSetBackupSchedule))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/backup-schedule", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleClearBackupSchedule))
	mux.HandleFunc("POST /api/v1/databases/{name}/backup-schedule/pause", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handlePauseBackupSchedule))
	mux.HandleFunc("POST /api/v1/databases/{name}/backup-schedule/resume", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleResumeBackupSchedule))

	// Public host access per database: AbilityWriteSensitive, it changes network exposure.
	// No GET: handleGetDatabase already returns the fields.
	mux.HandleFunc("PUT /api/v1/databases/{name}/public-access", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleSetDatabasePublicAccess))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/public-access", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleClearDatabasePublicAccess))
	// Connection pooler (database_pooler.go): it changes the URL every linked
	// app receives, so toggling it sits with public access at WriteSensitive.
	mux.HandleFunc("GET /api/v1/databases/{name}/pooler", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetDatabasePooler))
	mux.HandleFunc("POST /api/v1/databases/{name}/pooler", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleEnableDatabasePooler))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/pooler", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleDisableDatabasePooler))

	// Stop/start, per database (database_stop_start.go). AbilityWriteSensitive,
	// same tier public-access above uses: taking a database offline (and,
	// on start, back online) is real operational impact, not an ordinary
	// desired-state edit.
	mux.HandleFunc("POST /api/v1/databases/{name}/stop", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleStopDatabase))
	mux.HandleFunc("POST /api/v1/databases/{name}/start", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleStartDatabase))
	mux.HandleFunc("POST /api/v1/databases/{name}/restart", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.idempotent(rt.handleRestartDatabase)))

	// Sleep and wake (database_sleep.go): sleeping stops the database, so it matches stop; wake stays on Deploy.
	mux.HandleFunc("GET /api/v1/databases/{name}/sleep", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetDatabaseSleep))
	mux.HandleFunc("POST /api/v1/databases/{name}/sleep/now", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleSleepDatabaseNow))
	mux.HandleFunc("POST /api/v1/databases/{name}/sleep/wake", rt.requireAbilityForResource(AbilityDeploy, databaseResourceFromPath, rt.handleWakeDatabase))

	// Restore, per database (restore.go). AbilityRoot, not
	// AbilityWriteSensitive: see handleTriggerRestore's own doc comment
	// for why this, alone among every backup-related route, needs the
	// same top tier as node management and placement. History listing is
	// ordinary AbilityRead, the same boundary the backup history route
	// above already draws.
	mux.HandleFunc("POST /api/v1/databases/{name}/restore", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.idempotentCost(rt.handleTriggerRestore)))
	mux.HandleFunc("GET /api/v1/databases/{name}/restores", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListRestoreHistory))
	mux.HandleFunc("GET /api/v1/databases/{name}/restores/{restoreId}/verification", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetRestoreVerification))
	mux.HandleFunc("POST /api/v1/databases/{name}/restores/{restoreId}/verify", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleVerifyRestore))

	// Point-in-time restore (pitr.go): enabling/disabling PITR is
	// AbilityWriteSensitive, the same tier creating a backup target or
	// triggering an ordinary backup already uses; base backups are the
	// physical counterpart of an ordinary backup, same tier again.
	// Triggering an actual PITR restore is AbilityRoot, matching the
	// ordinary restore route above for the identical reason: it
	// overwrites a live database's actual data with no way back.
	mux.HandleFunc("POST /api/v1/databases/{name}/pitr", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleEnablePITR))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/pitr", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleDisablePITR))
	mux.HandleFunc("GET /api/v1/databases/{name}/pitr", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetPITRStatus))
	mux.HandleFunc("POST /api/v1/databases/{name}/base-backups", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleTriggerBaseBackup))
	mux.HandleFunc("GET /api/v1/databases/{name}/base-backups", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListBaseBackupHistory))
	// MongoDB oplog capture (oplog_capture.go): same tiers as the PITR toggle.
	mux.HandleFunc("POST /api/v1/databases/{name}/oplog-capture", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleEnableOplogCapture))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/oplog-capture", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleDisableOplogCapture))
	mux.HandleFunc("GET /api/v1/databases/{name}/oplog-capture", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetOplogCapture))
	mux.HandleFunc("POST /api/v1/databases/{name}/pitr-restore", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.idempotentCost(rt.handleTriggerPITRRestore)))
	mux.HandleFunc("GET /api/v1/databases/{name}/pitr-restores", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListPITRRestoreHistory))
	mux.HandleFunc("POST /api/v1/databases/{name}/major-upgrade", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleMajorUpgrade))
	mux.HandleFunc("GET /api/v1/databases/{name}/major-upgrade/check", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleMajorUpgradeCheck))
	mux.HandleFunc("GET /api/v1/databases/{name}/major-upgrades", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListMajorUpgrades))
	mux.HandleFunc("POST /api/v1/databases/{name}/major-upgrades/{id}/rollback", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleRollbackMajorUpgrade))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/major-upgrades/{id}/snapshot", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleDiscardMajorUpgradeSnapshot))

	// App service volume backups (app_volume_backups.go/
	// app_volume_backup_download.go/app_volume_backup_verify.go): the
	// exact same ability tiers as the database routes just above, applied
	// to a service's named volume instead of a managed database. See
	// those handlers' own doc comments for the per-route reasoning this
	// mirrors.
	mux.HandleFunc("GET /api/v1/backups/health", rt.requireAbility(AbilityRead, rt.handleBackupHealth))
	mux.HandleFunc("GET /api/v1/backups/drills", rt.requireAbility(AbilityRead, rt.handleListBackupDrills))
	mux.HandleFunc("GET /api/v1/backups/drills/{id}", rt.requireAbility(AbilityRead, rt.handleGetBackupDrill))
	mux.HandleFunc("POST /api/v1/backups/drill", rt.requireAbility(AbilityWriteSensitive, rt.handleBackupDrillLatest))
	mux.HandleFunc("POST /api/v1/backups/drills", rt.requireAbility(AbilityWriteSensitive, rt.handleStartBackupDrill))
	// Stop a running backup. A paused app is resumed and its post-backup hook still runs before the run ends as canceled.
	mux.HandleFunc("POST /api/v1/backups/runs/{id}/cancel", rt.requireAbility(AbilityWriteSensitive, rt.handleCancelBackup))
	// Stop a running restore drill and delete its scratch copy.
	mux.HandleFunc("POST /api/v1/backups/drills/{id}/cancel", rt.requireAbility(AbilityWriteSensitive, rt.handleCancelBackupDrill))
	// Stop a running restore. Refused with 409 once it has started to replace data.
	mux.HandleFunc("POST /api/v1/backups/restores/{id}/cancel", rt.requireAbility(AbilityRoot, rt.handleCancelRestore))
	mux.HandleFunc("POST /api/v1/backups/protection/refresh", rt.requireAbility(AbilityWriteSensitive, rt.handleRefreshBackupProtection))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/growth-check", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleVolumeGrowCheck))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/size-history", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleVolumeSizeHistory))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backup-policy", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetVolumeBackupPolicy))
	mux.HandleFunc("PUT /api/v1/apps/{name}/volumes/{volume}/backup-policy", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetVolumeBackupPolicy))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/backup-policy/preview", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleRetentionPreview))
	// Measure what a set of exclude paths would leave out of the next backup: read:sensitive like browsing the files.
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backup-policy/exclude-check", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleVolumeExcludeCheck))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/restore-to", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.idempotent(rt.handleVolumeRestoreTo)))
	// Restore proof of one app: newest passed restore drill of each volume and database.
	mux.HandleFunc("GET /api/v1/apps/{name}/restore-proof", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppRestoreProof))
	mux.HandleFunc("POST /api/v1/apps/{name}/restore-to-node", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.idempotent(rt.handleAppRestoreToNode)))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/backups", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleTriggerVolumeBackup))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backups", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListVolumeBackupHistory))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/download", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleDownloadVolumeBackup))
	// Browse one directory of a backup, or download it with archive=tar.gz: read:sensitive like the full download.
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/files", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleListVolumeBackupFiles))
	// Compare a backup with the live files: what a restore would add, overwrite and delete. Changes nothing.
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/restore-preview", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleVolumeRestorePreview))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeleteVolumeBackup))
	mux.HandleFunc("PUT /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/pin", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handlePinVolumeBackup))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/pin", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleUnpinVolumeBackup))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/verify", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleVerifyVolumeBackup))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/verifications", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListVolumeBackupVerifications))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/export", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleExportVolume))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/import", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleImportVolume))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/wipe", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleVolumeWipe))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/backup-schedule", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetVolumeBackupSchedule))
	mux.HandleFunc("PUT /api/v1/apps/{name}/volumes/{volume}/backup-schedule", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetVolumeBackupSchedule))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/backup-schedule/pause", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handlePauseVolumeBackupSchedule))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/backup-schedule/resume", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleResumeVolumeBackupSchedule))
	mux.HandleFunc("GET /api/v1/apps/{name}/compose-db-services", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListComposeDBServices))
	mux.HandleFunc("PUT /api/v1/apps/{name}/compose-db-services/{service}/backup-schedule", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetComposeDBBackupSchedule))
	mux.HandleFunc("POST /api/v1/apps/{name}/compose-db-services/{service}/backup-schedule/pause", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handlePauseComposeDBBackupSchedule))
	mux.HandleFunc("POST /api/v1/apps/{name}/compose-db-services/{service}/backup-schedule/resume", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleResumeComposeDBBackupSchedule))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/compose-db-services/{service}/backup-schedule", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeleteComposeDBBackupSchedule))
	mux.HandleFunc("GET /api/v1/apps/{name}/compose-db-services/{service}/backups", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListComposeDBBackupRuns))
	mux.HandleFunc("POST /api/v1/apps/{name}/compose-db-services/{service}/backups", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleTriggerComposeDBBackup))
	// AbilityRoot like the volume restore: it replaces the live database in place.
	mux.HandleFunc("POST /api/v1/apps/{name}/compose-db-services/{service}/backups/{run}/restore", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.idempotentCost(rt.handleRestoreComposeDBBackup)))

	// Volume file browser: reads need read:sensitive (contents can hold secrets), edits need write plus read:sensitive, so an operator can fix a config file without SSH.
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/files", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleListVolumeFiles))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/files/content", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleDownloadVolumeFile))
	mux.HandleFunc("PUT /api/v1/apps/{name}/volumes/{volume}/files/content", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.withReadSensitive(rt.handlePutVolumeFile)))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/volumes/{volume}/files/content", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.withReadSensitive(rt.handleDeleteVolumeFile)))
	// AbilityRoot like the full volume restore: it writes backup content into the live volume.
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/files/restore", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleRestoreVolumeFile))
	// SQLite databases inside a volume, and backing one up with SQLite's own copy.
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/sqlite", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleDetectVolumeSqlite))
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/sqlite", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleApplyVolumeSqlite))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/volumes/{volume}/backup-schedule", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleClearVolumeBackupSchedule))
	// AbilityRoot, matching the database restore route above exactly: see
	// handleTriggerVolumeRestore's own doc comment for why this is not a
	// lesser risk tier just because the target is a filesystem.
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/restore", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.idempotentCost(rt.handleTriggerVolumeRestore)))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/restores", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListVolumeRestoreHistory))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/restores/{restoreId}/verification", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetVolumeRestoreVerification))
	// Restore as a new volume (app_volume_clone_restore.go): the
	// non-destructive counterpart just above, the same AbilityWriteSensitive
	// tier the database clone-restore route below uses, see
	// handleVolumeCloneRestore's own doc comment for why.
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/restore-as-new", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.idempotent(rt.handleVolumeCloneRestore)))
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/clone-restores", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListVolumeCloneRestores))
	// Restore as a new database (database_clone_restore.go): the
	// non-destructive counterpart just above, AbilityWriteSensitive
	// rather than AbilityRoot, see handleCloneRestore's own doc comment
	// for why this endpoint doesn't need the top tier the in-place
	// restore route does. History listing is ordinary AbilityRead, the
	// same boundary the in-place restore history route above draws.
	// Import (database_import.go): a dump streamed into the database; AbilityRoot like restore since it can replace live data.
	mux.HandleFunc("GET /api/v1/databases/{name}/import", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleDatabaseImportCheck))
	mux.HandleFunc("POST /api/v1/databases/{name}/import", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleDatabaseImport))
	mux.HandleFunc("POST /api/v1/databases/{name}/restore-as-new", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.idempotent(rt.handleCloneRestore)))
	mux.HandleFunc("GET /api/v1/databases/{name}/clone-restores", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListCloneRestores))
	// Restore one table of a backup under a new name: root like the other writes into a live database.
	mux.HandleFunc("POST /api/v1/databases/{name}/restore-table", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.idempotentCost(rt.handleRestoreDatabaseTable)))
	mux.HandleFunc("GET /api/v1/databases/{name}/table-restores", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleListTableRestores))
	// Branch (database_branch.go): a new independent database from a backup or point in time, same tier as restore-as-new.
	mux.HandleFunc("POST /api/v1/databases/{name}/branches", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleCreateDatabaseBranch))
	mux.HandleFunc("GET /api/v1/databases/{name}/branches", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleListDatabaseBranches))
	// Masking rules (database_masking.go): changing them needs the same tier as reading database secrets.
	mux.HandleFunc("GET /api/v1/databases/{name}/masking", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseMasking))
	mux.HandleFunc("PUT /api/v1/databases/{name}/masking", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionAdmin, rt.handleSetDatabaseMasking))
	mux.HandleFunc("GET /api/v1/databases/{name}/branch-capabilities", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleBranchCapabilities))
	mux.HandleFunc("GET /api/v1/databases/{name}/branches/{branch}", rt.requireAbilityForBranch(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseBranch))
	mux.HandleFunc("GET /api/v1/databases/{name}/branches/{branch}/schema-diff", rt.requireAbilityForBranch(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetBranchSchemaDiff))
	// Compares the schemas of two PostgreSQL databases the caller can read and returns the SQL that would make {name} match ?with. The SQL is never run.
	mux.HandleFunc("GET /api/v1/databases/{name}/schema-compare", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleCompareDatabaseSchemas))
	mux.HandleFunc("PATCH /api/v1/databases/{name}/branches/{branch}", rt.requireAbilityForBranch(AbilityRoot, dbauthz.ActionWrite, rt.handlePatchDatabaseBranch))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/branches/{branch}", rt.requireAbilityForBranch(AbilityRoot, dbauthz.ActionAdmin, rt.handleDeleteDatabaseBranch))
	mux.HandleFunc("POST /api/v1/databases/{name}/branches/{branch}/reset", rt.requireAbilityForBranch(AbilityRoot, dbauthz.ActionAdmin, rt.handleResetDatabaseBranch))
	mux.HandleFunc("POST /api/v1/databases/{name}/branches/{branch}/promote", rt.requireAbilityForBranch(AbilityRoot, dbauthz.ActionAdmin, rt.handlePromoteDatabaseBranch))
	// Refresh (database_branch_refresh.go): the same tier as reset, since it copies the parent's data into the branch again.
	mux.HandleFunc("GET /api/v1/databases/{name}/branches/{branch}/refresh", rt.requireAbilityForBranch(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetBranchRefresh))
	mux.HandleFunc("PUT /api/v1/databases/{name}/branches/{branch}/refresh", rt.requireAbilityForBranch(AbilityRoot, dbauthz.ActionAdmin, rt.handleSetBranchRefresh))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/branches/{branch}/refresh", rt.requireAbilityForBranch(AbilityRoot, dbauthz.ActionAdmin, rt.handleDeleteBranchRefresh))
	mux.HandleFunc("POST /api/v1/databases/{name}/branches/{branch}/refresh/run", rt.requireAbilityForBranch(AbilityRoot, dbauthz.ActionAdmin, rt.handleRunBranchRefresh))

	// Object-storage attachment per app: AbilityWriteSensitive, it decides which bucket credentials
	// the container receives. No GET: handleGetApp already returns storage_target_id.
	mux.HandleFunc("PUT /api/v1/apps/{name}/storage", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetAppStorage))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/storage", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleClearAppStorage))

	// Real app-to-database attachment (apps_database.go): AbilityWrite,
	// not AbilityDeploy, since this is a config write, not itself a
	// deploy trigger (the next reconcile picks up the change on its own
	// schedule, the same "desired state changes, containers converge
	// later" shape PUT .../storage/.../node/.../project already have).
	mux.HandleFunc("PUT /api/v1/apps/{name}/database", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppDatabase))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/database", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleClearAppDatabase))
	// Multi-connection app-to-database (apps_connections.go): the
	// DatabaseEnv-map-backed sibling of PUT/DELETE .../database just
	// above, for an app that connects to more than one managed database.
	// Same AbilityWrite tier and "config write, not a deploy trigger"
	// reasoning; GET is AbilityRead like any other app-detail read.
	mux.HandleFunc("GET /api/v1/apps/{name}/connections", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppConnections))
	mux.HandleFunc("POST /api/v1/apps/{name}/connections", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleCreateAppConnection))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/connections/{env_var}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeleteAppConnection))
	mux.HandleFunc("POST /api/v1/apps/{name}/connections/{env_var}/test", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleCheckAppConnection))
	mux.HandleFunc("GET /api/v1/apps/{name}/connectable-databases", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListConnectableDatabases))
	// One Vault-sourced env var declaration at a time (apps_vault_env.go):
	// same AbilityWrite tier and "config write, not a deploy trigger"
	// reasoning as PUT/DELETE .../database just above.
	mux.HandleFunc("PUT /api/v1/apps/{name}/vault-env/{key}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppVaultEnv))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/vault-env/{key}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleClearAppVaultEnv))
	// One preview-specific env var override at a time (apps_preview_env.go):
	// same AbilityWrite tier and "config write, not a deploy trigger"
	// reasoning as PUT/DELETE .../vault-env just above; only takes effect
	// the next time a preview environment is created from this app.
	mux.HandleFunc("PUT /api/v1/apps/{name}/preview-env/{key}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppPreviewEnvOverride))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/preview-env/{key}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleClearAppPreviewEnvOverride))
	mux.HandleFunc("GET /api/v1/apps/{name}/preview-env-exclude", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppPreviewEnvExcludes))
	mux.HandleFunc("PUT /api/v1/apps/{name}/preview-env-exclude/{key}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppPreviewEnvExclude(true)))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/preview-env-exclude/{key}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppPreviewEnvExclude(false)))
	// Branch-scoped env var overrides (apps_branch_env.go): a narrower,
	// pattern-matched sibling of PUT/DELETE .../preview-env just above,
	// only applied when a preview's own branch matches. POST can carry a
	// secret-marked value, so it's gated at AbilityWriteSensitive, the
	// same tier PUT .../secrets/{key} uses; GET and DELETE never expose
	// or require a value, so they stay at AbilityRead/AbilityWrite.
	mux.HandleFunc("GET /api/v1/apps/{name}/branch-env", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppBranchEnv))
	mux.HandleFunc("POST /api/v1/apps/{name}/branch-env", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetAppBranchEnv))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/branch-env/{id}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeleteAppBranchEnv))
	mux.HandleFunc("GET /api/v1/apps/{name}/contexts", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppContexts))
	mux.HandleFunc("PUT /api/v1/apps/{name}/contexts", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetAppContext))
	mux.HandleFunc("GET /api/v1/apps/{name}/build-settings", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppBuildSettings))
	mux.HandleFunc("PUT /api/v1/apps/{name}/build-settings", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppBuildSettings))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/contexts", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeleteAppContext))
	mux.HandleFunc("GET /api/v1/apps/{name}/effective-config", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetEffectiveConfig))
	// Outbound allowlist per app: AbilityWriteSensitive, it changes the exfiltration surface.
	// GET has its own route since an unset policy is the common case.
	mux.HandleFunc("GET /api/v1/apps/{name}/egress-policy", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppEgressPolicy))
	mux.HandleFunc("PUT /api/v1/apps/{name}/egress-policy", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetAppEgressPolicy))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/egress-policy", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleClearAppEgressPolicy))
	// Credential broker routes: AbilityWriteSensitive, they decide which upstream receives a stored secret.
	mux.HandleFunc("GET /api/v1/apps/{name}/credential-brokers", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppBrokers))
	mux.HandleFunc("PUT /api/v1/apps/{name}/credential-brokers", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetAppBroker))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/credential-brokers/{route}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeleteAppBroker))
	mux.HandleFunc("GET /api/v1/apps/{name}/health", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppHealth))
	mux.HandleFunc("PUT /api/v1/apps/{name}/health", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppHealth))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/health", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleClearAppHealth))
	mux.HandleFunc("GET /api/v1/apps/{name}/health/self-heal", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppSelfHeal))
	mux.HandleFunc("PATCH /api/v1/apps/{name}/health/self-heal", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePatchAppSelfHeal))
	mux.HandleFunc("GET /api/v1/apps/{name}/health/probes", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppProbes))
	// Health check auto-detect (apps_health_discover.go): AbilityRead, the
	// same tier GET .../diagnose already uses for an active probe against
	// a running container (routes.go), since this changes nothing and
	// only reads what the container's own HTTP port already exposes.
	mux.HandleFunc("POST /api/v1/apps/{name}/health/discover", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleDiscoverAppHealth))
	// Attach/detach a named Docker volume outside a redeploy
	// (apps_volumes_attach.go): AbilityWrite, the same tier health above
	// uses, since this is an ordinary declarative resource, not a secret
	// or network-exfiltration surface like egress-policy/storage.
	mux.HandleFunc("PUT /api/v1/apps/{name}/volumes", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppVolumes))
	rt.registerAppFilesRoutes(mux)
}
