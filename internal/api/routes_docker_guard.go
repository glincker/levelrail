package api

import "net/http"

func (rt *Router) registerDockerGuardRoutes(mux *http.ServeMux) {
	// Docker API guard status (Security settings page): AbilityRead like system/doctor.
	mux.HandleFunc("GET /api/v1/system/docker-guard", rt.requireAbility(AbilityRead, rt.handleGetDockerGuard))
	// Switching modes changes the host-protection boundary, so AbilityRoot.
	mux.HandleFunc("PUT /api/v1/system/docker-guard", rt.requireAbility(AbilityRoot, rt.handleUpdateDockerGuard))
	// Well known entry points of this server, AbilityRead like system/doctor.
	mux.HandleFunc("GET /api/v1/system/endpoints", rt.requireAbility(AbilityRead, rt.handleSystemEndpoints))
	// Fallback mirror health: newest tag each one answers and which lag, AbilityRead.
	mux.HandleFunc("GET /api/v1/system/mirrors", rt.requireAbility(AbilityRead, rt.handleSystemMirrors))
	mux.HandleFunc("GET /api/v1/system/janitor", rt.requireAbility(AbilityRead, rt.handleGetJanitor))
	mux.HandleFunc("GET /api/v1/system/janitor/runs", rt.requireAbility(AbilityRead, rt.handleListJanitorRuns))
	// The policy and a run decide what gets deleted from the host, so AbilityRoot.
	mux.HandleFunc("PUT /api/v1/system/janitor/policy", rt.requireAbility(AbilityRoot, rt.handleUpdateJanitorPolicy))
	mux.HandleFunc("POST /api/v1/system/janitor/run", rt.requireAbility(AbilityRoot, rt.handleRunJanitor))
	mux.HandleFunc("GET /api/v1/system/disk-autopilot", rt.requireAbility(AbilityRead, rt.handleGetDiskAutopilot))
	// Turning it on or running it removes data from the host, so AbilityRoot.
	mux.HandleFunc("PUT /api/v1/system/disk-autopilot", rt.requireAbility(AbilityRoot, rt.handlePutDiskAutopilot))
	mux.HandleFunc("POST /api/v1/system/disk-autopilot/run", rt.requireAbility(AbilityRoot, rt.handleRunDiskAutopilot))
	mux.HandleFunc("POST /api/v1/system/disk/gc", rt.requireAbility(AbilityRoot, rt.handleDiskGC))
	mux.HandleFunc("GET /api/v1/system/encryption-keys", rt.requireAbility(AbilityRead, rt.handleGetEncryptionKeys))
	// Rotation rewrites every secret of an app, and the policy drives alerts: both AbilityRoot, rotation also needs step-up.
	mux.HandleFunc("PUT /api/v1/system/encryption-keys/policy", rt.requireAbility(AbilityRoot, rt.handleUpdateKeyPolicy))
	mux.HandleFunc("POST /api/v1/system/encryption-keys/rotate", rt.requireAbility(AbilityRoot, rt.handleRotateDEK))
	// A drill unwraps every stored secret in memory and may read a key file, so AbilityRoot plus step-up; writes nothing.
	mux.HandleFunc("POST /api/v1/system/encryption-keys/drill", rt.requireAbility(AbilityRoot, rt.handleKeyDrill))
	mux.HandleFunc("POST /api/v1/system/encryption-keys/escrow-check", rt.requireAbility(AbilityRoot, rt.handleKeyEscrowCheck))
	mux.HandleFunc("GET /api/v1/system/restart", rt.requireAbility(AbilityRead, rt.handleGetSystemRestart))
	// Exiting the process drops every in-flight request and node session, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/system/restart", rt.requireAbility(AbilityRoot, rt.handleSystemRestart))
	mux.HandleFunc("GET /api/v1/system/mode-suggestion", rt.requireAbility(AbilityRoot, rt.handleGetModeSuggestion))
	mux.HandleFunc("GET /api/v1/local-mode", rt.requireAbility(AbilityRead, rt.handleGetLocalMode))
	// A reset deletes every app, secret and database record of the instance, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/local-mode/reset", rt.requireAbility(AbilityRoot, rt.handleLocalModeReset))
	// The CLI console acts with the caller's full token, so root like the app terminal; step-up is checked inside.
	mux.HandleFunc("GET /api/v1/system/cli-console/commands", rt.requireAbility(AbilityRoot, rt.handleCLIConsoleCommands))
	mux.HandleFunc("GET /api/v1/system/cli-console/session", rt.requireAbility(AbilityRoot, rt.handleCLIConsoleSession))
	mux.HandleFunc("GET /api/v1/system/control-plane-health", rt.requireAbility(AbilityRead, rt.handleGetCPHealth))
	// Statement text from the control plane's own database is admin only, like processes.
	mux.HandleFunc("GET /api/v1/system/slow-statements", rt.requireAbility(AbilityRoot, rt.handleGetSlowStatements))
	mux.HandleFunc("GET /api/v1/system/footprint", rt.requireAbility(AbilityRead, rt.handleGetIdleFootprint))
	// Checkpointing and ANALYZE briefly hold the single database connection, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/system/control-plane-health/fix", rt.requireAbility(AbilityRoot, rt.handleCPHealthFix))
	mux.HandleFunc("GET /api/v1/system/integrity", rt.requireAbility(AbilityRead, rt.handleGetIntegrity))
	mux.HandleFunc("POST /api/v1/system/integrity/check", rt.requireAbility(AbilityRoot, rt.handleIntegrityCheck))
	// Stages a replacement of the whole control plane database for the next boot, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/system/integrity/restore", rt.requireAbility(AbilityRoot, rt.handleIntegrityRestore))
	mux.HandleFunc("DELETE /api/v1/system/integrity/restore", rt.requireAbility(AbilityRoot, rt.handleIntegrityCancelRestore))
	mux.HandleFunc("GET /api/v1/system/db-space", rt.requireAbility(AbilityRead, rt.handleGetDBSpace))
	mux.HandleFunc("GET /api/v1/system/telemetry/storage", rt.requireAbility(AbilityRead, rt.handleGetTelemetryStorage))
	// A preview runs uncached scans of the telemetry database, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/system/telemetry/storage/preview", rt.requireAbility(AbilityRoot, rt.handlePreviewTelemetryStorage))
	// Deletes stored telemetry, so AbilityRoot; it refuses while enforcement is off.
	mux.HandleFunc("POST /api/v1/system/telemetry/storage/reclaim", rt.requireAbility(AbilityRoot, rt.handleReclaimTelemetryStorage))
	// VACUUM holds the single writer connection, so AbilityRoot, and it only runs on request.
	mux.HandleFunc("POST /api/v1/system/db-space/compact", rt.requireAbility(AbilityRoot, rt.handleCompactDB))
	// Process names and memory of the control plane host are admin only.
	mux.HandleFunc("GET /api/v1/system/processes", rt.requireAbility(AbilityRoot, rt.handleGetSystemProcesses))
	// Service and process names of the host are admin only.
	mux.HandleFunc("GET /api/v1/system/host-facts", rt.requireAbility(AbilityRoot, rt.handleGetHostFacts))
	// Walks the host disk and returns folder names, so AbilityRoot.
	mux.HandleFunc("GET /api/v1/system/disk/folders", rt.requireAbility(AbilityRoot, rt.handleGetDiskFolders))
	mux.HandleFunc("GET /api/v1/system/networks", rt.requireAbility(AbilityRead, rt.handleGetSystemNetworks))
	// Removes Docker networks, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/system/networks/prune", rt.requireAbility(AbilityRoot, rt.handlePruneSystemNetworks))
	mux.HandleFunc("GET /api/v1/mesh/settings", rt.requireAbility(AbilityRead, rt.handleGetMeshSettings))
	// Turning the mesh on or off changes how every node talks to this host, so AbilityRoot.
	mux.HandleFunc("PUT /api/v1/mesh/settings", rt.requireAbility(AbilityRoot, rt.handleUpdateMeshSettings))
	// Detects a local Tailscale or WireGuard link and the public exposure before and after; read only.
	mux.HandleFunc("GET /api/v1/system/private-access", rt.requireAbility(AbilityRead, rt.handleGetPrivateAccess))
	// Moves chosen apps' direct ports onto the private address, which changes who can reach them, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/system/private-access/apply", rt.requireAbility(AbilityRoot, rt.handleApplyPrivateAccess))
	// Puts apps back on the bind they had before an apply, so AbilityRoot like apply.
	mux.HandleFunc("POST /api/v1/system/private-access/revert", rt.requireAbility(AbilityRoot, rt.handleRevertPrivateAccess))
}
