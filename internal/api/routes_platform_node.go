package api

import "net/http"

// registerNodeRoutes registers the nodes, mesh, provisioning and node providers routes.
func (rt *Router) registerNodeRoutes(mux *http.ServeMux) {
	// Nodes: fleet-level infrastructure, not scoped to any
	// one app, so every route here requires AbilityRoot specifically
	// rather than AbilityRead/AbilityWrite: minting a join token or
	// removing a node is a materially more sensitive operation than
	// editing one app's config, the same reasoning secrets.go's
	// AbilityWriteSensitive already applies one level down at the
	// per-app layer.
	mux.HandleFunc("GET /api/v1/nodes", rt.requireAbility(AbilityRoot, rt.handleListNodes))
	mux.HandleFunc("GET /api/v1/nodes/scale-in/preview", rt.requireAbility(AbilityRoot, rt.handleNodeScaleInPreview))
	mux.HandleFunc("GET /api/v1/deploy-targets", rt.requireAbility(AbilityRoot, rt.handleListDeployTargets))
	mux.HandleFunc("GET /api/v1/nodes/certificates", rt.requireAbility(AbilityRoot, rt.handleListNodeCertificates))
	mux.HandleFunc("POST /api/v1/nodes/certificates/renew", rt.requireAbility(AbilityRoot, rt.handleBulkRenewNodeCertificates))
	mux.HandleFunc("GET /api/v1/nodes/{id}", rt.requireAbility(AbilityRoot, rt.handleGetNode))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteNode))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/workloads", rt.requireAbility(AbilityRoot, rt.handleSetNodeWorkloads))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/region", rt.requireAbility(AbilityRoot, rt.handleSetNodeRegion))
	mux.HandleFunc("POST /api/v1/nodes/join-tokens", rt.requireAbility(AbilityRoot, rt.handleCreateNodeJoinToken))
	mux.HandleFunc("GET /api/v1/nodes/join-tokens", rt.requireAbility(AbilityRoot, rt.handleListPendingNodeJoinTokens))
	mux.HandleFunc("DELETE /api/v1/nodes/join-tokens", rt.requireAbility(AbilityRoot, rt.handleRevokeNodeJoinTokens))
	mux.HandleFunc("DELETE /api/v1/nodes/join-tokens/{id}", rt.requireAbility(AbilityRoot, rt.handleRevokeNodeJoinToken))
	// Health, cordon, drain, same AbilityRoot boundary as
	// every other node route above.
	mux.HandleFunc("GET /api/v1/nodes/{id}/health", rt.requireAbility(AbilityRoot, rt.handleGetNodeHealth))
	mux.HandleFunc("POST /api/v1/nodes/{id}/cordon", rt.requireAbility(AbilityRoot, rt.handleCordonNode))
	mux.HandleFunc("GET /api/v1/nodes/{id}/wake", rt.requireAbility(AbilityRoot, rt.handleGetNodeWake))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/wake", rt.requireAbility(AbilityRoot, rt.handleSetNodeWake))
	mux.HandleFunc("POST /api/v1/nodes/{id}/wake", rt.requireAbility(AbilityRoot, rt.idempotent(rt.handleWakeNode)))
	mux.HandleFunc("POST /api/v1/nodes/{id}/uncordon", rt.requireAbility(AbilityRoot, rt.handleUncordonNode))
	mux.HandleFunc("POST /api/v1/nodes/{id}/drain", rt.requireAbility(AbilityRoot, rt.handleDrainNode))
	mux.HandleFunc("GET /api/v1/nodes/{id}/drain-plan", rt.requireAbility(AbilityRoot, rt.handleGetDrainPlan))
	// Reports the hardware facts and health of one server.
	mux.HandleFunc("GET /api/v1/nodes/{id}/hardware", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeHardware))
	// Maintenance windows: reads for anyone who can read, changes at the same boundary as cordon.
	// SSH guard: blocks sources of repeated SSH login failures on one node.
	mux.HandleFunc("GET /api/v1/nodes/{id}/ssh-guard", rt.requireAbilityForResource(AbilityRead, nodeResourceFromPath, rt.handleGetSSHGuard))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/ssh-guard", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSetSSHGuard))
	mux.HandleFunc("POST /api/v1/nodes/{id}/ssh-guard/unblock", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSSHGuardUnblock))
	mux.HandleFunc("POST /api/v1/nodes/{id}/ssh-guard/allow", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSSHGuardAllow))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}/ssh-guard/allow", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSSHGuardDisallow))
	mux.HandleFunc("GET /api/v1/nodes/{id}/maintenance", rt.requireAbility(AbilityRead, rt.handleListNodeMaintenance))
	mux.HandleFunc("POST /api/v1/nodes/{id}/maintenance", rt.requireAbility(AbilityRoot, rt.handleCreateNodeMaintenance))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}/maintenance/{window}", rt.requireAbility(AbilityRoot, rt.handleDeleteNodeMaintenance))
	mux.HandleFunc("GET /api/v1/maintenance", rt.requireAbility(AbilityRead, rt.handleListAllMaintenance))
	// Read, not root: rows are filtered by the caller's app and database policies; org tenants get 403.
	mux.HandleFunc("GET /api/v1/nodes/{id}/resources", rt.requireAbility(AbilityRead, rt.handleListNodeResources))
	// Mesh status and key rotation, same AbilityRoot boundary: WireGuard
	// peer/handshake data and a node's own key material are fleet
	// infrastructure, not app-scoped, matching every other node route
	// above.
	mux.HandleFunc("GET /api/v1/mesh", rt.requireAbility(AbilityRoot, rt.handleGetMeshStatus))
	mux.HandleFunc("POST /api/v1/nodes/{id}/mesh/rotate-key", rt.requireAbility(AbilityRoot, rt.handleRotateNodeMeshKey))
	mux.HandleFunc("POST /api/v1/nodes/{id}/mesh/rejoin", rt.requireAbility(AbilityRoot, rt.handleRejoinNodeMesh))
	// Network topology: a read-only, whole-mesh summary (nodes, apps,
	// databases, load balancers, app-to-database connections). Unlike
	// every other node/mesh route above, AbilityRead rather than
	// AbilityRoot: it exposes no key material, no join tokens, and no
	// mutation, just the same placement/DNS-name facts already visible
	// piecemeal across GET /apps, /databases and /nodes.
	mux.HandleFunc("GET /api/v1/network/topology", rt.requireAbility(AbilityRead, rt.handleGetNetworkTopology))
	// Proxy/traffic: per-domain reachability (CrossNodeIngress, see
	// doctor_cross_node_ingress.go) plus TLS status, joined for the
	// Traffic/Proxy dashboard page. Same AbilityRead boundary as
	// topology above, same reasoning: read-only, no key material.
	mux.HandleFunc("GET /api/v1/network/proxy", rt.requireAbility(AbilityRead, rt.handleGetNetworkProxy))
	mux.HandleFunc("GET /api/v1/network/proxy/config", rt.requireAbility(AbilityRead, rt.handleGetNetworkProxyConfig))
	// Provider connections: seeing status and catalogs is a plain read
	// (no credential value is ever returned); connecting, testing and
	// disconnecting is write:sensitive so a team can be granted exactly
	// that. Creating VMs and join tokens stays AbilityRoot below.
	mux.HandleFunc("GET /api/v1/node-providers", rt.requireAbility(AbilityRead, rt.handleListNodeProviders))
	mux.HandleFunc("POST /api/v1/node-providers", rt.requireAbility(AbilityWriteSensitive, rt.handleSetNodeProviderCredential))
	mux.HandleFunc("POST /api/v1/node-providers/{provider}/test", rt.requireAbility(AbilityWriteSensitive, rt.handleTestNodeProvider))
	mux.HandleFunc("DELETE /api/v1/node-providers/{provider}", rt.requireAbility(AbilityWriteSensitive, rt.handleDisconnectNodeProvider))
	mux.HandleFunc("GET /api/v1/node-providers/{provider}/regions", rt.requireAbility(AbilityRead, rt.handleListNodeProviderRegions))
	mux.HandleFunc("GET /api/v1/node-providers/{provider}/sizes", rt.requireAbility(AbilityRead, rt.handleListNodeProviderSizes))
	// One read for a provider page: plugin state, credential state, its servers, spend and activity, scoped to the caller.
	mux.HandleFunc("GET /api/v1/node-providers/{provider}/hub", rt.requireAbility(AbilityRead, rt.handleNodeProviderHub))
	// Account readiness: what a plugin provider account still lacks, and one click prepare. Owner only, enforced in the handlers.
	mux.HandleFunc("GET /api/v1/node-providers/{provider}/readiness", rt.requireAbility(AbilityRead, rt.handleGetNodeProviderReadiness))
	// Create the missing free resources for the named checks. Never deletes and never makes billable resources.
	mux.HandleFunc("POST /api/v1/node-providers/{provider}/readiness/prepare", rt.requireAbility(AbilityWriteSensitive, rt.handlePrepareNodeProviderReadiness))
	mux.HandleFunc("GET /api/v1/node-providers/{provider}/capabilities", rt.requireAbility(AbilityRoot, rt.handleGetNodeProviderCapabilities))
	mux.HandleFunc("GET /api/v1/node-providers/{provider}/resources", rt.requireAbility(AbilityRoot, rt.handleListNodeProviderResources))
	mux.HandleFunc("GET /api/v1/node-providers/{provider}/spend", rt.requireAbility(AbilityRoot, rt.handleGetNodeProviderSpend))
	// Spend lock: reads follow team visibility, writes are root only.
	mux.HandleFunc("GET /api/v1/spend-budgets", rt.requireAbility(AbilityRead, rt.handleListSpendBudgets))
	mux.HandleFunc("PUT /api/v1/spend-budgets", rt.requireAbility(AbilityRoot, rt.handlePutSpendBudget))
	mux.HandleFunc("GET /api/v1/spend-budgets/summary", rt.requireAbility(AbilityRead, rt.handleSpendBudgetSummary))
	mux.HandleFunc("DELETE /api/v1/spend-budgets/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteSpendBudget))
	mux.HandleFunc("POST /api/v1/nodes/provision", rt.requireAbility(AbilityRoot, rt.idempotentCost(rt.handleCreateNodeProvision)))
	// A top-level sibling of /api/v1/nodes/{id}/..., not nested under it:
	// "/api/v1/nodes/provisions/{id}" and "/api/v1/nodes/{id}/health"
	// would be two equally-specific wildcard patterns net/http's own
	// ServeMux refuses to register together.
	rt.registerBootstrapScriptRoutes(mux)
	mux.HandleFunc("GET /api/v1/node-provisions", rt.requireAbility(AbilityRoot, rt.handleListNodeProvisions))
	mux.HandleFunc("GET /api/v1/node-provisions/{id}", rt.requireAbility(AbilityRoot, rt.handleGetNodeProvision))
	mux.HandleFunc("DELETE /api/v1/node-provisions/{id}", rt.requireAbility(AbilityRoot, rt.handleDestroyNodeProvision))
	// Asks the provider whether a failed provision with an unknown outcome has a server; only a no answer releases its spend.
	mux.HandleFunc("POST /api/v1/node-provisions/{id}/confirm-gone", rt.requireAbility(AbilityRoot, rt.handleConfirmNodeProvisionGone))
	// SSH node provisioning: AbilityRoot like every node route (an SSH credential is as sensitive as a join token).
	// The show route stays a top-level sibling: nesting {id} under /nodes/ would conflict with /nodes/{id}/health.
	mux.HandleFunc("POST /api/v1/nodes/ssh-provision", rt.requireAbility(AbilityRoot, rt.handleCreateSSHNodeProvision))
	mux.HandleFunc("POST /api/v1/nodes/ssh-provision/preflight", rt.requireAbility(AbilityRoot, rt.handleSSHProvisionPreflight))
	mux.HandleFunc("GET /api/v1/ssh-node-provisions", rt.requireAbility(AbilityRoot, rt.handleListSSHNodeProvisions))
	mux.HandleFunc("GET /api/v1/ssh-node-provisions/{id}", rt.requireAbility(AbilityRoot, rt.handleGetSSHNodeProvision))
	mux.HandleFunc("GET /api/v1/ssh-node-provisions/{id}/host-key", rt.requireAbility(AbilityRoot, rt.handleGetSSHProvisionHostKey))
	mux.HandleFunc("POST /api/v1/ssh-node-provisions/{id}/host-key/accept", rt.requireAbility(AbilityRoot, rt.handleAcceptSSHProvisionHostKey))
	// Node-level metrics (sum of per-container samples for everything
	// placed on this node, see handleQueryNodeMetrics's own doc comment
	// for exactly what that does and doesn't mean): same AbilityRoot
	// boundary and nil-telemetry 501 shape as every route above, and the
	// same query-param contract as GET /apps/{name}/metrics above it.
	mux.HandleFunc("GET /api/v1/nodes/{id}/metrics", rt.requireAbility(AbilityRoot, rt.handleQueryNodeMetrics))
	// Per-app usage is AbilityRead: the handler keeps only apps the caller may read.
	mux.HandleFunc("GET /api/v1/nodes/{id}/app-usage", rt.requireAbility(AbilityRead, rt.handleNodeAppUsage))
	rt.registerHostIORoutes(mux)
	rt.registerKernelEventRoutes(mux)
	rt.registerDiskHealthRoutes(mux)
	rt.registerDiskAddRoutes(mux)
	rt.registerPatchSafetyRoutes(mux)
	rt.registerRuntimeUpdateRoutes(mux)
	rt.registerNodeProfileRoutes(mux)
	rt.registerStoragePoolRoutes(mux)
	rt.registerVolumeSnapshotRoutes(mux)
	rt.registerTransferRoutes(mux)
	rt.registerThreatRoutes(mux)
	rt.registerServerAccountRoutes(mux)
	rt.registerOutageRoutes(mux)
	rt.registerSyslogRoutes(mux)
	rt.registerProviderStatusRoutes(mux)
	rt.registerWallboardRoutes(mux)
	rt.registerGPUMetricRoutes(mux)
	mux.HandleFunc("GET /api/v1/nodes/{id}/thresholds", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeThresholds))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/thresholds", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSetNodeThresholds))
	// Fleet-wide latest CPU/memory/disk snapshot plus rollup
	// (node_resource_usage.go), the node-scoped counterpart to
	// GET /apps/resource-usage above: registered as a literal path
	// segment under /nodes/, which Go's net/http mux matches ahead of
	// the /nodes/{id} wildcard above regardless of registration order,
	// the same precedent apps/resource-usage already relies on.
	mux.HandleFunc("GET /api/v1/nodes/resource-usage", rt.requireAbility(AbilityRoot, rt.handleFleetResourceUsage))
	// Latest OS-patch reading (internal/telemetry/hostpatch.go's
	// HostPatchCollector), a single current fact rather than a time
	// series, same AbilityRoot boundary as every other node route.
	mux.HandleFunc("GET /api/v1/nodes/{id}/patch-status", rt.requireAbility(AbilityRoot, rt.handleGetNodePatchStatus))
	mux.HandleFunc("POST /api/v1/nodes/{id}/patch/preview", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodePatchPreview))
	mux.HandleFunc("POST /api/v1/nodes/{id}/patch/apply", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodePatchApply))
	// Returns one server's OS update settings and state.
	mux.HandleFunc("GET /api/v1/nodes/{id}/os-updates", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeOSUpdates))
	// Turns OS updates on or off for one server.
	mux.HandleFunc("PUT /api/v1/nodes/{id}/os-updates", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSetNodeOSUpdates))
	// Returns the running or last multi server OS update.
	mux.HandleFunc("GET /api/v1/nodes/patch-batch", rt.requireAbility(AbilityRoot, rt.handleGetNodePatchBatch))
	// Updates the previewed servers one at a time.
	mux.HandleFunc("POST /api/v1/nodes/patch-batch", rt.requireAbility(AbilityRoot, rt.handleStartNodePatchBatch))
	// Stops the multi server OS update after the current server finishes.
	mux.HandleFunc("POST /api/v1/nodes/patch-batch/stop", rt.requireAbility(AbilityRoot, rt.handleStopNodePatchBatch))
	mux.HandleFunc("GET /api/v1/nodes/{id}/patch/runs", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleListNodePatchRuns))
	mux.HandleFunc("GET /api/v1/nodes/{id}/events", rt.requireAbility(AbilityRoot, rt.handleListNodeEvents))
	// Health timeline, doctor checks and fleet version skew (node_insight.go).
	mux.HandleFunc("GET /api/v1/nodes/{id}/timeline", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeTimeline))
	mux.HandleFunc("GET /api/v1/nodes/{id}/doctor", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeDoctor))
	mux.HandleFunc("GET /api/v1/nodes/{id}/agent-update", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeAgentUpdate))
	mux.HandleFunc("POST /api/v1/nodes/{id}/agent-update/hold", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeAgentUpdateControl("hold")))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}/agent-update/hold", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeAgentUpdateControl("unhold")))
	mux.HandleFunc("POST /api/v1/nodes/{id}/agent-update/override", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeAgentUpdateControl("override")))
	mux.HandleFunc("GET /api/v1/agent-update/rollout", rt.requireAbility(AbilityRoot, rt.handleAgentUpdateRollout))
	mux.HandleFunc("POST /api/v1/agent-update/rollout/pause", rt.requireAbility(AbilityRoot, rt.handleAgentUpdateRolloutControl("pause")))
	mux.HandleFunc("POST /api/v1/agent-update/rollout/resume", rt.requireAbility(AbilityRoot, rt.handleAgentUpdateRolloutControl("resume")))
	mux.HandleFunc("POST /api/v1/agent-update/rollout/abort", rt.requireAbility(AbilityRoot, rt.handleAgentUpdateRolloutControl("abort")))
	mux.HandleFunc("GET /api/v1/nodes/version-skew", rt.requireAbility(AbilityRoot, rt.handleNodeVersionSkew))
	// Rough disk/memory exhaustion projection (node_capacity_forecast.go),
	// a read-and-suggest layer over the same host samples
	// patch-status/metrics above read, same AbilityRoot boundary and
	// nil-telemetry 501 shape as every other node route.
	mux.HandleFunc("GET /api/v1/nodes/{id}/capacity-forecast", rt.requireAbility(AbilityRoot, rt.handleNodeCapacityForecast))
	mux.HandleFunc("GET /api/v1/nodes/{id}/capacity", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeCapacity))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/guardrails", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handlePutNodeGuardrails))
	mux.HandleFunc("POST /api/v1/nodes/{id}/cleanup", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeCleanup))
	mux.HandleFunc("GET /api/v1/nodes/{id}/cleanup-runs", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleListNodeCleanupRuns))
	// Agent certificate lifecycle (node_cert.go, ADR 021).
	mux.HandleFunc("POST /api/v1/nodes/{id}/reenroll-token", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleCreateNodeReenrollToken))
	mux.HandleFunc("POST /api/v1/nodes/{id}/revoke-cert", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleRevokeNodeCert))
	// Trust panel (node_trust.go): what was verified and when.
	mux.HandleFunc("GET /api/v1/nodes/{id}/security", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeTrust))
	mux.HandleFunc("GET /api/v1/nodes/{id}/security/events", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleListNodeSecurityEvents))
	mux.HandleFunc("GET /api/v1/nodes/{id}/ssh-host-key", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeSSHHostKey))
	mux.HandleFunc("POST /api/v1/nodes/{id}/ssh-host-key/accept", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleAcceptNodeSSHHostKey))
	// Returns a server's latest configuration snapshot compared with the accepted baseline.
	mux.HandleFunc("GET /api/v1/nodes/{id}/baseline", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeBaseline))
	// Accepts exactly the snapshot that was shown as the new baseline.
	mux.HandleFunc("POST /api/v1/nodes/{id}/baseline/accept", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleAcceptNodeBaseline))
	mux.HandleFunc("POST /api/v1/nodes/{id}/cert/renew", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleRenewNodeCert))
	mux.HandleFunc("POST /api/v1/nodes/{id}/cert/drill", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeCertDrill))
	rt.registerMultiNodeRoutes(mux)
	rt.registerFleetRoutes(mux)
}
