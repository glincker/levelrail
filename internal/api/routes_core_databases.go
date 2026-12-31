package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/dbauthz"
)

// registerDatabaseRoutes registers the database engines, databases and external databases routes.
func (rt *Router) registerDatabaseRoutes(mux *http.ServeMux) {
	// Databases CRUD. No PUT: engine, version and name never change in place (that is a migration).
	// The engine registry list sits first since it is not scoped to one database.
	mux.HandleFunc("GET /api/v1/database-engines", rt.requireAbility(AbilityRead, rt.handleListDatabaseEngines))
	mux.HandleFunc("GET /api/v1/database-engines/{id}/latest", rt.requireAbility(AbilityRead, rt.handleLatestDatabaseVersion))

	mux.HandleFunc("GET /api/v1/databases", rt.requireAbility(AbilityRead, rt.handleListDatabases))
	mux.HandleFunc("POST /api/v1/databases", rt.requireAbility(AbilityWrite, rt.idempotent(rt.handleCreateDatabase)))
	// Per-database authz and audit happen in the handler, at the single-item ability.
	mux.HandleFunc("POST /api/v1/databases/bulk", rt.requireAbility(AbilityWriteSensitive, rt.handleBulkDatabases))
	// Resource-scoped, same reasoning as the apps routes above.
	mux.HandleFunc("GET /api/v1/databases/{name}", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetDatabase))
	mux.HandleFunc("DELETE /api/v1/databases/{name}", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleDeleteDatabase))
	mux.HandleFunc("GET /api/v1/databases/{name}/provision", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetDatabaseProvision))
	mux.HandleFunc("GET /api/v1/databases/{name}/provision/stream", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.withStreamReauth(databaseResourceFromPath, rt.handleDatabaseProvisionStream)))
	mux.HandleFunc("POST /api/v1/databases/{name}/provision/retry", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleRetryDatabaseProvision))
	mux.HandleFunc("POST /api/v1/databases/{name}/provision/discard", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleDiscardPendingDatabase))
	mux.HandleFunc("PUT /api/v1/databases/{name}/pending-settings", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleUpdatePendingDatabase))
	mux.HandleFunc("GET /api/v1/databases/{name}/status", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleDatabaseStatus))
	// Read copies in other zones. Adding or removing one puts the data on another node, so it is database admin.
	mux.HandleFunc("GET /api/v1/databases/{name}/copies", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListDatabaseCopies))
	mux.HandleFunc("POST /api/v1/databases/{name}/copies", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionAdmin, rt.handleAddDatabaseCopy))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/copies/{node}", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionAdmin, rt.handleRemoveDatabaseCopy))
	mux.HandleFunc("POST /api/v1/databases/{name}/copies/{node}/promote", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionAdmin, rt.handlePromoteDatabaseReplica))
	mux.HandleFunc("GET /api/v1/databases/{name}/replica/status", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleDatabaseReplicaStatus))
	mux.HandleFunc("POST /api/v1/databases/{name}/replica/run", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionAdmin, rt.handleRunDatabasePromotion))

	// Telemetry query, the database counterpart to
	// GET /apps/{name}/metrics, /logs, /logs/stream above: same
	// TelemetryQuerier/logBroadcaster gating (501 when unconfigured).
	// database_metrics.go/database_logs.go share the actual query/stream
	// logic with their app equivalents via queryResourceMetrics/
	// queryResourceLogs/streamResourceLogs (metrics.go/logs.go/
	// live_logs.go), parameterized on a resourceLookup, not a
	// hand-copied duplicate.
	mux.HandleFunc("GET /api/v1/databases/{name}/metrics", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleQueryDatabaseMetrics))
	// Sampled health figures are counts only, so they share the metrics read boundary.
	mux.HandleFunc("GET /api/v1/databases/{name}/health-figures", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetDatabaseHealthFigures))
	mux.HandleFunc("GET /api/v1/databases/{name}/logs", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleQueryDatabaseLogs))
	mux.HandleFunc("GET /api/v1/databases/{name}/logs/stream", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.withStreamReauth(databaseResourceFromPath, rt.handleLiveDatabaseLogStream)))
	// Plain-text export of a bounded window, same AbilityRead boundary as the query route.
	mux.HandleFunc("GET /api/v1/databases/{name}/logs/download", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleDownloadDatabaseLogs))

	// Slow query log, Postgres/MySQL only (database_slow_queries.go's own
	// doc comment explains why Redis and every other engine return 400):
	// parses the same stored container log lines the routes above expose,
	// rather than a new telemetry source.
	mux.HandleFunc("GET /api/v1/databases/{name}/slow-queries", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleQueryDatabaseSlowQueries))
	// Live counts for engines with no data browser; index names can name tenants.
	mux.HandleFunc("GET /api/v1/databases/{name}/engine-stats", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseEngineStats))
	// Stored table and index sizes; names can name tenants, so they share the engine-stats boundary.
	mux.HandleFunc("GET /api/v1/databases/{name}/growth", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseGrowth))
	// Read-only performance findings; they carry other sessions' statement text, so they need query access.
	mux.HandleFunc("GET /api/v1/databases/{name}/advisor", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleGetDatabaseAdvisor))
	// Fixed maintenance statements from the advisor; they change the database, so they need write access.
	mux.HandleFunc("GET /api/v1/databases/{name}/maintenance", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleListDatabaseMaintenance))
	mux.HandleFunc("POST /api/v1/databases/{name}/maintenance", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleStartDatabaseMaintenance))
	mux.HandleFunc("POST /api/v1/databases/{name}/maintenance/{id}/cancel", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleCancelDatabaseMaintenance))
	// Lists live sessions and who blocks whom; statement text is masked, so it needs query access.
	mux.HandleFunc("GET /api/v1/databases/{name}/sessions", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleListDatabaseSessions))
	// Names the root blocker, how many wait behind it and the next step.
	mux.HandleFunc("GET /api/v1/databases/{name}/sessions/diagnosis", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDiagnoseDatabaseSessions))
	// Cancels a session's statement, behind the same gate as the write console.
	mux.HandleFunc("POST /api/v1/databases/{name}/sessions/{pid}/cancel", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleCancelDatabaseSession))
	// Ends a session and rolls its transaction back.
	mux.HandleFunc("POST /api/v1/databases/{name}/sessions/{pid}/end", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleEndDatabaseSession))
	// Changes session timeouts from the shown values and restarts the database.
	mux.HandleFunc("POST /api/v1/databases/{name}/sessions/timeouts", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleSetDatabaseSessionTimeouts))
	// Database viewer: row data and SQL are sensitive, so reads are
	// AbilityReadSensitive; the write console is AbilityRoot (admin only).
	mux.HandleFunc("GET /api/v1/databases/{name}/schema", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseSchema))
	mux.HandleFunc("GET /api/v1/databases/{name}/tables/{schema}/{table}/rows", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseTableRows))
	mux.HandleFunc("POST /api/v1/databases/{name}/tables/{schema}/{table}/rows/edit", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleEditDatabaseRows))
	mux.HandleFunc("POST /api/v1/databases/{name}/tables/{schema}/{table}/rows/import", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleImportDatabaseCSV))
	mux.HandleFunc("GET /api/v1/databases/{name}/tables/{schema}/{table}/structure", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseTableStructure))
	mux.HandleFunc("POST /api/v1/databases/{name}/query", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDatabaseQuery))
	mux.HandleFunc("POST /api/v1/databases/{name}/query/write", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleDatabaseQueryWrite))
	mux.HandleFunc("POST /api/v1/databases/{name}/explain", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDatabaseExplain))
	// Static per engine capability model plus viewer limits; drives the explorer UI.
	mux.HandleFunc("GET /api/v1/databases/{name}/explorer/capabilities", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseExplorerCapabilities))
	mux.HandleFunc("GET /api/v1/databases/{name}/keys", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleScanDatabaseKeys))
	mux.HandleFunc("GET /api/v1/databases/{name}/key", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseKey))
	mux.HandleFunc("GET /api/v1/databases/{name}/redis/info", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetRedisInfo))
	mux.HandleFunc("GET /api/v1/databases/{name}/redis/slowlog", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetRedisSlowlog))
	mux.HandleFunc("GET /api/v1/databases/{name}/redis/clients", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetRedisClients))
	// Sampled memory report: key names and sizes, never values.
	mux.HandleFunc("GET /api/v1/databases/{name}/redis/usage", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetRedisUsage))
	mux.HandleFunc("POST /api/v1/databases/{name}/redis/write", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleRedisWrite))
	mux.HandleFunc("GET /api/v1/databases/{name}/mongo/collections", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetMongoCollections))
	mux.HandleFunc("POST /api/v1/databases/{name}/mongo/find", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleMongoFind))
	mux.HandleFunc("GET /api/v1/databases/{name}/audit", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionAdmin, rt.handleListDatabaseStatementAudit))
	mux.HandleFunc("GET /api/v1/databases/{name}/dynamo/tables", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDynamoTables))
	mux.HandleFunc("POST /api/v1/databases/{name}/dynamo/query", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDynamoQuery))
	mux.HandleFunc("POST /api/v1/databases/{name}/dynamo/scan", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDynamoScan))
	mux.HandleFunc("GET /api/v1/databases/{name}/query-history", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleListDatabaseQueryHistory))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/query-history", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleClearDatabaseQueryHistory))
	mux.HandleFunc("GET /api/v1/databases/{name}/saved-queries", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleListDatabaseSavedQueries))
	mux.HandleFunc("POST /api/v1/databases/{name}/saved-queries", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleSaveDatabaseQuery))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/saved-queries/{id}", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleDeleteDatabaseSavedQuery))
	// Watches one of your saved queries on an interval and alerts when its first cell meets a condition.
	mux.HandleFunc("GET /api/v1/databases/{name}/saved-queries/{id}/chart", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDatabaseQueryChart))
	mux.HandleFunc("PUT /api/v1/databases/{name}/saved-queries/{id}/watch", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handlePutDatabaseQueryWatch))
	// Stops watching a saved query and clears its alert state. Only the watch owner or an administrator may.
	mux.HandleFunc("DELETE /api/v1/databases/{name}/saved-queries/{id}/watch", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDeleteDatabaseQueryWatch))
	// Lists your watched saved queries of a database with their state, never the statement. Administrators see all.
	mux.HandleFunc("GET /api/v1/databases/{name}/query-watches", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleListDatabaseQueryWatches))

	// Scheduled SQL. A statement that writes has its own route, behind the same gate as the write console.
	// Lists your scheduled statements of a database with their last run. Administrators see all.
	mux.HandleFunc("GET /api/v1/databases/{name}/sql-schedules/{id}/report", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetSQLReport))
	mux.HandleFunc("PUT /api/v1/databases/{name}/sql-schedules/{id}/report", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handlePutSQLReport))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/sql-schedules/{id}/report", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleDeleteSQLReport))
	mux.HandleFunc("GET /api/v1/databases/{name}/schema-history", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetSchemaHistory))
	mux.HandleFunc("GET /api/v1/databases/{name}/sql-schedules", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleListSQLSchedules))
	// Runs a read only SELECT on a cron schedule as you.
	mux.HandleFunc("POST /api/v1/databases/{name}/sql-schedules", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleCreateSQLSchedule))
	// Runs a statement that changes data on a cron schedule as you. The body must repeat the database name.
	mux.HandleFunc("POST /api/v1/databases/{name}/sql-schedules/write", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleCreateSQLWriteSchedule))
	// Lists the runs of one scheduled statement, newest first, with row count and first rows.
	mux.HandleFunc("GET /api/v1/databases/{name}/sql-schedules/{id}/runs", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleListSQLScheduleRuns))
	// Pauses a scheduled statement. A run that already started finishes.
	mux.HandleFunc("POST /api/v1/databases/{name}/sql-schedules/{id}/pause", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handlePauseSQLSchedule))
	// Resumes a paused statement from now, when its creator may still run it.
	mux.HandleFunc("POST /api/v1/databases/{name}/sql-schedules/{id}/resume", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleResumeSQLSchedule))
	// Changes the name, cron expression or timezone of a scheduled statement. The statement itself never changes.
	mux.HandleFunc("PATCH /api/v1/databases/{name}/sql-schedules/{id}", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleUpdateSQLSchedule))
	// Runs a scheduled statement now, as its creator. One that changes data needs write access and the database name in the body.
	mux.HandleFunc("POST /api/v1/databases/{name}/sql-schedules/{id}/run", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleRunSQLSchedule))
	// Deletes a scheduled statement and its run history.
	mux.HandleFunc("DELETE /api/v1/databases/{name}/sql-schedules/{id}", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDeleteSQLSchedule))

	// Resource right-sizing, the database counterpart to
	// GET /apps/{name}/resource-recommendation above
	// (database_resource_recommendation.go).
	mux.HandleFunc("GET /api/v1/databases/{name}/resource-recommendation", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleDatabaseResourceRecommendation))

	// Placement, the database counterpart to
	// PUT /apps/{name}/node above: same AbilityRoot gating.
	mux.HandleFunc("PUT /api/v1/databases/{name}/node", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleSetDatabaseNode))

	// External databases: connected, never run, by this platform. Anything
	// that dials out or reveals a credential is admin only.
	mux.HandleFunc("GET /api/v1/external-databases", rt.requireAbility(AbilityRead, rt.handleListExternalDatabases))
	mux.HandleFunc("POST /api/v1/external-databases", rt.requireAbility(AbilityRoot, rt.handleCreateExternalDatabase))
	mux.HandleFunc("POST /api/v1/external-databases/test", rt.requireAbility(AbilityRoot, rt.handleTestExternalDatabase))
	mux.HandleFunc("GET /api/v1/external-databases/candidates", rt.requireAbility(AbilityRoot, rt.handleListExternalDatabaseCandidates))
	mux.HandleFunc("GET /api/v1/external-databases/providers", rt.requireAbility(AbilityRoot, rt.handleListExternalDatabaseProviders))
	mux.HandleFunc("POST /api/v1/external-databases/parse", rt.requireAbility(AbilityRoot, rt.handleParseExternalDatabaseURL))
	mux.HandleFunc("POST /api/v1/external-databases/adopt", rt.requireAbility(AbilityRoot, rt.handleAdoptExternalDatabase))
	mux.HandleFunc("GET /api/v1/external-databases/{name}", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetExternalDatabase))
	mux.HandleFunc("PUT /api/v1/external-databases/{name}", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleUpdateExternalDatabase))
	mux.HandleFunc("DELETE /api/v1/external-databases/{name}", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleDeleteExternalDatabase))
	mux.HandleFunc("POST /api/v1/external-databases/{name}/probe", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleProbeExternalDatabase))
	mux.HandleFunc("GET /api/v1/apps/{name}/sqlite-move", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetSqliteMove))
	mux.HandleFunc("GET /api/v1/apps/{name}/sqlite-move/files", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleListSqliteFiles))
	mux.HandleFunc("POST /api/v1/apps/{name}/sqlite-move/plan", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handlePlanSqliteMove))
	mux.HandleFunc("POST /api/v1/apps/{name}/sqlite-move/rehearse", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleRehearseSqliteMove))
	mux.HandleFunc("POST /api/v1/apps/{name}/sqlite-move/switch", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSwitchSqliteMove))
	mux.HandleFunc("POST /api/v1/apps/{name}/sqlite-move/undo", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleUndoSqliteMove))
	mux.HandleFunc("GET /api/v1/external-databases/{name}/backups", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListExternalDatabaseBackups))
	mux.HandleFunc("POST /api/v1/external-databases/{name}/backups", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleTriggerExternalDatabaseBackup))
	mux.HandleFunc("POST /api/v1/external-databases/{name}/backups/{runId}/restore-test", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleTestExternalDatabaseBackup))
	mux.HandleFunc("PUT /api/v1/external-databases/{name}/backup-schedule", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleSetExternalDatabaseBackupSchedule))
	mux.HandleFunc("DELETE /api/v1/external-databases/{name}/backup-schedule", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleClearExternalDatabaseBackupSchedule))
	mux.HandleFunc("GET /api/v1/external-databases/{name}/password", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleRevealExternalDatabasePassword))
}
