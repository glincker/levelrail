package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/quota"
)

// registerProjectRoutes registers the projects, organizations, environments and deploy approvals routes.
func (rt *Router) registerProjectRoutes(mux *http.ServeMux) {
	// Projects (projects.go): a lightweight, non-auth organizational
	// grouping, explicitly not the deferred Phase 4 teams/RBAC work (see
	// that file's own package doc comment). AbilityRead/AbilityWrite,
	// the same ordinary boundary apps/databases CRUD already uses, not
	// AbilityRoot: unlike a node (real infrastructure),
	// creating or deleting a project has no fleet-level consequence.
	mux.HandleFunc("GET /api/v1/projects", rt.requireAbility(AbilityRead, rt.handleListProjects))
	mux.HandleFunc("POST /api/v1/projects", rt.requireAbility(AbilityWrite, rt.handleCreateProject))
	mux.HandleFunc("GET /api/v1/projects/{id}", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProject)))
	mux.HandleFunc("PATCH /api/v1/projects/{id}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleRenameProject)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteProject)))
	// Default environment per project (project_default_env.go): a create naming a project but no environment joins it.
	mux.HandleFunc("PUT /api/v1/projects/{id}/default-environment", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSetProjectDefaultEnvironment)))
	mux.HandleFunc("POST /api/v1/projects/default-environments/backfill", rt.requireAbility(AbilityWrite, rt.handleBackfillDefaultEnvironments))
	// Bulk restart every app filed under this project (project_restart.go):
	// AbilityDeploy, the same ability POST /api/v1/apps/{name}/restart
	// itself uses, not AbilityWrite, since this triggers a real container
	// recreation rather than an ordinary label edit.
	mux.HandleFunc("POST /api/v1/projects/{id}/restart", rt.requireAbility(AbilityDeploy, rt.requireProjectAccess(AbilityDeploy, rt.handleRestartProject)))

	// Stop/start (handleStopProject/handleStartProject's own doc
	// comments): same AbilityDeploy tier as the per-app
	// POST /api/v1/apps/{name}/stop and .../start routes, the same class
	// of lifecycle action, applied to every app and database in the
	// project at once. The handler then applies each resource's own route
	// checks, so databases additionally need write:sensitive.
	mux.HandleFunc("POST /api/v1/projects/{id}/stop", rt.requireAbility(AbilityDeploy, rt.requireProjectAccess(AbilityDeploy, rt.handleStopProject)))
	mux.HandleFunc("POST /api/v1/projects/{id}/start", rt.requireAbility(AbilityDeploy, rt.requireProjectAccess(AbilityDeploy, rt.handleStartProject)))

	// Topology (topology.go): a read-only diagram-ready graph derived
	// from this project's existing desired state, AbilityRead like the
	// project read itself above, not a new server-side list filter (see
	// this file's own package doc comment on why apps/databases stay
	// client-filtered elsewhere): a graph's nodes and edges aren't a
	// list page.
	// Compose export (project_export.go): AbilityReadSensitive since env is
	// read; include_secrets is gated again on write:sensitive in the handler.
	mux.HandleFunc("POST /api/v1/projects/{id}/clone", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleCloneProject)))
	mux.HandleFunc("POST /api/v1/projects/{id}/save-as-template", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSaveProjectAsTemplate)))
	rt.initProjectRestorePoints()
	mux.HandleFunc("POST /api/v1/projects/{id}/restore-points", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.idempotent(rt.handleCreateRestorePoint))))
	mux.HandleFunc("GET /api/v1/projects/{id}/restore-points", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListRestorePoints)))
	mux.HandleFunc("GET /api/v1/projects/{id}/restore-points/{pointId}", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetRestorePoint)))
	mux.HandleFunc("POST /api/v1/projects/{id}/restore-points/{pointId}/restore", rt.requireAbility(AbilityRoot, rt.requireProjectAccess(AbilityRoot, rt.idempotentCost(rt.handleRestoreRestorePoint))))
	mux.HandleFunc("GET /api/v1/projects/{id}/restore-schedule", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetRestoreSchedule)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/restore-schedule", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.handlePutRestoreSchedule)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/restore-points/{pointId}", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.handleDeleteRestorePoint)))
	mux.HandleFunc("GET /api/v1/projects/{id}/export", rt.requireAbility(AbilityReadSensitive, rt.requireProjectAccess(AbilityReadSensitive, rt.handleExportProject)))
	// .lrx archive (project_transfer.go): write:sensitive, per-app and secret checks run in the handlers.
	mux.HandleFunc("POST /api/v1/projects/{id}/export", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.handleExportProjectArchive)))
	mux.HandleFunc("POST /api/v1/projects/import/plan", rt.requireAbility(AbilityWriteSensitive, rt.handleImportProjectPlan))
	mux.HandleFunc("POST /api/v1/projects/import", rt.requireAbility(AbilityWriteSensitive, rt.handleImportProject))
	// Install wide topology graph, limited to resources the caller can read. format=json, mermaid or dot.
	mux.HandleFunc("GET /api/v1/topology", rt.requireAbility(AbilityRead, rt.handleGetTopology))
	// App to app calls seen in stored spans, limited to apps the caller can read.
	mux.HandleFunc("GET /api/v1/service-map", rt.requireAbility(AbilityRead, rt.handleGetServiceMap))
	mux.HandleFunc("GET /api/v1/projects/{id}/topology", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProjectTopology)))
	mux.HandleFunc("GET /api/v1/projects/{id}/apps", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListProjectApps)))
	// Per-user unapplied canvas changes (canvas_draft.go), stored with the caller's own preferences.
	mux.HandleFunc("GET /api/v1/projects/{id}/canvas-draft", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetCanvasDraft)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/canvas-draft", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handlePutCanvasDraft)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/canvas-draft", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteCanvasDraft)))
	// Per-user named map views (canvas_views.go): list needs read, saving needs write on the project.
	mux.HandleFunc("GET /api/v1/projects/{id}/canvas-views", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListCanvasViews)))
	mux.HandleFunc("POST /api/v1/projects/{id}/canvas-views", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleCreateCanvasView)))
	mux.HandleFunc("PATCH /api/v1/projects/{id}/canvas-views/{viewId}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handlePatchCanvasView)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/canvas-views/{viewId}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteCanvasView)))
	// Per-user saved card positions (canvas_layout.go); the handler needs read on the project and writes only the caller's row.
	mux.HandleFunc("GET /api/v1/projects/{id}/canvas-layout", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetCanvasLayout)))
	mux.HandleFunc("PATCH /api/v1/projects/{id}/canvas-layout", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handlePatchCanvasLayout)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/canvas-layout", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteCanvasLayout)))
	// Shared folders of apps and databases (project_groups.go); the handler checks the project ref and filters members by visibility.
	mux.HandleFunc("GET /api/v1/projects/{id}/groups", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListProjectGroups)))
	mux.HandleFunc("POST /api/v1/projects/{id}/groups", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleCreateProjectGroup)))
	mux.HandleFunc("PATCH /api/v1/projects/{id}/groups/{groupId}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleUpdateProjectGroup)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/groups/{groupId}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteProjectGroup)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/groups/{groupId}/members", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSetProjectGroupMembers)))
	// Service graph and ordered deploy or rollback of the whole project (project_services.go): the plan is the default, apply runs it.
	mux.HandleFunc("GET /api/v1/projects/{id}/services", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProjectServices)))
	mux.HandleFunc("POST /api/v1/projects/{id}/deploy", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleProjectDeploy)))
	mux.HandleFunc("POST /api/v1/projects/{id}/rollback", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleProjectRollback)))
	mux.HandleFunc("GET /api/v1/projects/{id}/databases", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListProjectDatabases)))

	// Organizations (organizations.go): groups projects, same ordinary
	// AbilityRead/AbilityWrite boundary as projects above.
	mux.HandleFunc("GET /api/v1/organizations", rt.requireAbility(AbilityRead, rt.handleListOrganizations))
	mux.HandleFunc("POST /api/v1/organizations", rt.requireAbility(AbilityWrite, rt.handleCreateOrganization))
	mux.HandleFunc("GET /api/v1/organizations/{id}", rt.requireAbility(AbilityRead, rt.handleGetOrganization))
	mux.HandleFunc("DELETE /api/v1/organizations/{id}", rt.requireAbility(AbilityWrite, rt.handleDeleteOrganization))
	// Profile and home (organization_profile.go): the team gate answers 404 to non-members.
	mux.HandleFunc("PATCH /api/v1/organizations/{id}", rt.requireAbility(AbilityWrite, rt.handlePatchOrganization))
	mux.HandleFunc("GET /api/v1/organizations/{id}/avatar", rt.requireAbility(AbilityRead, rt.handleGetOrganizationAvatar))
	mux.HandleFunc("PUT /api/v1/organizations/{id}/avatar", rt.requireAbility(AbilityWrite, rt.handlePutOrganizationAvatar))
	mux.HandleFunc("DELETE /api/v1/organizations/{id}/avatar", rt.requireAbility(AbilityWrite, rt.handleDeleteOrganizationAvatar))
	mux.HandleFunc("GET /api/v1/organizations/{id}/banner-image", rt.requireAbility(AbilityRead, rt.handleGetOrganizationBannerImage))
	mux.HandleFunc("PUT /api/v1/organizations/{id}/banner-image", rt.requireAbility(AbilityWrite, rt.handlePutOrganizationBannerImage))
	mux.HandleFunc("DELETE /api/v1/organizations/{id}/banner-image", rt.requireAbility(AbilityWrite, rt.handleDeleteOrganizationBannerImage))
	mux.HandleFunc("POST /api/v1/organizations/{id}/banner-image/import", rt.requireAbility(AbilityWrite, rt.handleImportOrganizationBannerImage))
	mux.HandleFunc("GET /api/v1/organizations/presets", rt.requireAbility(AbilityRead, rt.handleListOrganizationPresets))
	mux.HandleFunc("GET /api/v1/organizations/{id}/summary", rt.requireAbility(AbilityRead, rt.handleGetOrganizationSummary))
	mux.HandleFunc("GET /api/v1/organizations/{id}/activity", rt.requireAbility(AbilityRead, rt.handleListOrganizationActivity))
	mux.HandleFunc("PUT /api/v1/projects/{id}/organization", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSetProjectOrganization)))

	// Shared env vars every project filed under this organization
	// inherits (organization_env.go), the base layer beneath
	// projects/{id}/env below.
	mux.HandleFunc("GET /api/v1/organizations/{id}/env", rt.requireAbility(AbilityRead, rt.handleGetOrganizationEnv))
	mux.HandleFunc("PUT /api/v1/organizations/{id}/env", rt.requireAbility(AbilityWrite, rt.handleSetOrganizationEnv))

	// Secret-backed shared env vars at the organization tier
	// (shared_env_secrets.go/organization_env.go): the encrypted
	// counterpart to the plain-value GET/PUT above, reusing
	// internal/secrets.Manager (Router.secrets) for the actual
	// encryption.
	mux.HandleFunc("GET /api/v1/organizations/{id}/env/all", rt.requireAbility(AbilityRead, rt.handleListOrganizationEnvAll))
	mux.HandleFunc("GET /api/v1/organizations/{id}/env/usage", rt.requireAbility(AbilityRead, rt.handleOrganizationEnvUsage))
	mux.HandleFunc("GET /api/v1/organizations/{id}/env/secrets", rt.requireAbility(AbilityRead, rt.handleListOrganizationEnvSecretKeys))
	mux.HandleFunc("PUT /api/v1/organizations/{id}/env/secrets/{key}", rt.requireAbility(AbilityWrite, rt.handleSetOrganizationEnvSecret))
	mux.HandleFunc("POST /api/v1/organizations/{id}/env/secrets/{key}/rotate", rt.requireAbility(AbilityWriteSensitive, rt.handleRotateOrganizationEnvSecret))
	mux.HandleFunc("DELETE /api/v1/organizations/{id}/env/secrets/{key}", rt.requireAbility(AbilityWrite, rt.handleDeleteOrganizationEnvSecret))

	// Environments (environments.go): staging/production-style labels
	// scoped to a project, tagged onto a service via its own app route.
	mux.HandleFunc("GET /api/v1/projects/{id}/environments", rt.requireAbility(AbilityRead, rt.handleListEnvironments))
	mux.HandleFunc("POST /api/v1/projects/{id}/environments", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleCreateEnvironment)))
	mux.HandleFunc("POST /api/v1/projects/{id}/environments/ladder", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleCreateEnvironmentLadder)))
	// Cross-environment env var drift check (environment_compare.go):
	// resolved effective env vars for two of this project's environments,
	// secret values always redacted.
	mux.HandleFunc("GET /api/v1/projects/{id}/environments/compare", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleCompareEnvironmentEnv)))
	// Update Environment. Protected environments need write:sensitive and, in a team, an admin or owner.
	mux.HandleFunc("PATCH /api/v1/environments/{id}", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleUpdateEnvironment)))
	// Delete Environment. Protected environments need write:sensitive and, in a team, an admin or owner.
	mux.HandleFunc("DELETE /api/v1/environments/{id}", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleDeleteEnvironment)))
	mux.HandleFunc("PUT /api/v1/apps/{name}/environment", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppEnvironment))

	// Clone environment (environment_clone.go): copy a whole
	// environment's app set plus config into a brand-new environment,
	// AbilityDeploy-gated like promote.go's own trigger route since it
	// actually deploys real containers, not just database rows.
	// Bulk promote (environment_promote.go): whole environment diff, then one request and one approval batch.
	mux.HandleFunc("GET /api/v1/projects/{id}/environments/promote-preview", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleEnvironmentPromotePreview)))
	mux.HandleFunc("POST /api/v1/projects/{id}/environments/promote", rt.requireAbility(AbilityDeploy, rt.requireProjectAccess(AbilityDeploy, rt.idempotent(rt.handleEnvironmentPromote))))
	// Promotion history and undo (environment_promotions.go).
	mux.HandleFunc("GET /api/v1/environments/{id}/promotions", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleListEnvironmentPromotions)))
	mux.HandleFunc("POST /api/v1/environments/{id}/promotions/{promotionId}/undo", rt.requireAbility(AbilityDeploy, rt.requireEnvironmentGrant(AbilityDeploy, rt.idempotent(rt.handleUndoEnvironmentPromotion))))
	mux.HandleFunc("POST /api/v1/deploy-approvals/batches/{batch}/approve", rt.requireAbility(AbilityDeploy, rt.handleApproveDeployApprovalBatch))
	// Environment quota: the lowest ceiling of team, project and environment wins.
	mux.HandleFunc("GET /api/v1/environments/{id}/quota", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleGetQuota(quota.ScopeEnvironment))))
	mux.HandleFunc("PUT /api/v1/environments/{id}/quota", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleSetQuota(quota.ScopeEnvironment))))
	mux.HandleFunc("DELETE /api/v1/environments/{id}/quota", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleDeleteQuota(quota.ScopeEnvironment))))
	// Environment defaults: resources inherited by new apps and the default deny network flag.
	mux.HandleFunc("GET /api/v1/environments/{id}/defaults", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleGetEnvironmentDefaults)))
	mux.HandleFunc("PUT /api/v1/environments/{id}/defaults", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleSetEnvironmentDefaults)))
	mux.HandleFunc("DELETE /api/v1/environments/{id}/defaults", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleDeleteEnvironmentDefaults)))
	mux.HandleFunc("GET /api/v1/environments/{id}/clone/preview", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleEnvironmentClonePreview)))
	mux.HandleFunc("POST /api/v1/environments/{id}/clone", rt.requireAbility(AbilityDeploy, rt.requireEnvironmentGrant(AbilityDeploy, rt.handleEnvironmentClone)))
	// Sandboxes (sandboxes.go): short-lived clones with a git ref, owner-scoped, reaped on expiry.
	mux.HandleFunc("POST /api/v1/sandboxes", rt.requireAbility(AbilityDeploy, rt.handleCreateSandbox))
	mux.HandleFunc("GET /api/v1/sandboxes", rt.requireAbility(AbilityRead, rt.handleListSandboxes))
	mux.HandleFunc("GET /api/v1/sandboxes/{id}", rt.requireAbility(AbilityRead, rt.handleGetSandbox))
	mux.HandleFunc("POST /api/v1/sandboxes/{id}/extend", rt.requireAbility(AbilityDeploy, rt.handleExtendSandbox))
	mux.HandleFunc("DELETE /api/v1/sandboxes/{id}", rt.requireAbility(AbilityDeploy, rt.handleDeleteSandbox))

	// Deploy approvals (deploy_approvals.go): the real two-person gate
	// behind a protected environment's confirm: true, replacing a
	// same-actor confirm flag. List/get are AbilityRead; approve/reject
	// are AbilityDeploy, the same tier the gated deploy/promote itself
	// needs, plus loadDecidableApproval's own same-actor rejection.
	mux.HandleFunc("GET /api/v1/deploy-approvals", rt.requireAbility(AbilityRead, rt.handleListDeployApprovals))
	mux.HandleFunc("GET /api/v1/deploy-approvals/{id}", rt.requireAbility(AbilityRead, rt.handleGetDeployApproval))
	mux.HandleFunc("POST /api/v1/deploy-approvals/{id}/approve", rt.requireAbility(AbilityDeploy, rt.handleApproveDeployApproval))
	mux.HandleFunc("POST /api/v1/deploy-approvals/{id}/reject", rt.requireAbility(AbilityDeploy, rt.handleRejectDeployApproval))

	// Chat-interactive deploy approval (chat_interactions.go): a
	// Slack/Discord button click posts back here, unauthenticated like
	// POST .../webhooks/github/{name} above; its own signature check
	// (Slack HMAC, Discord Ed25519) stands in for auth, and the decision
	// itself runs through the exact same functions the gated routes
	// above call.
	mux.HandleFunc("POST /api/v1/webhooks/slack/interactions", rt.handleSlackInteraction)
	mux.HandleFunc("POST /api/v1/webhooks/discord/interactions", rt.handleDiscordInteraction)

	// Shared env vars every service tagged with this environment inherits
	// (environment_env.go): the tier between organizations/{id}/env and
	// projects/{id}/env above and a service's own env below.
	mux.HandleFunc("GET /api/v1/environments/{id}/env", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleGetEnvironmentEnv)))
	mux.HandleFunc("PUT /api/v1/environments/{id}/env", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleSetEnvironmentEnv)))

	// Secret-backed shared env vars at the environment tier, mirroring
	// the organization tier's own four routes above.
	mux.HandleFunc("GET /api/v1/environments/{id}/env/all", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleListEnvironmentEnvAll)))
	mux.HandleFunc("GET /api/v1/environments/{id}/env/usage", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleEnvironmentEnvUsage)))
	mux.HandleFunc("GET /api/v1/environments/{id}/env/secrets", rt.requireAbility(AbilityRead, rt.requireEnvironmentGrant(AbilityRead, rt.handleListEnvironmentEnvSecretKeys)))
	mux.HandleFunc("PUT /api/v1/environments/{id}/env/secrets/{key}", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleSetEnvironmentEnvSecret)))
	mux.HandleFunc("POST /api/v1/environments/{id}/env/secrets/{key}/rotate", rt.requireAuth(rt.requireEnvironmentGrant(AbilityRead, rt.requireAbility(AbilityWriteSensitive, rt.handleRotateEnvironmentEnvSecret))))
	mux.HandleFunc("DELETE /api/v1/environments/{id}/env/secrets/{key}", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleDeleteEnvironmentEnvSecret)))

	// Copy chosen shared env keys from another environment of the same project,
	// with a dry run; secret values move server side and are never returned.
	mux.HandleFunc("POST /api/v1/environments/{id}/env/copy", rt.requireAbility(AbilityWrite, rt.requireEnvironmentGrant(AbilityWrite, rt.handleCopyEnvironmentEnv)))

	// Shared env vars every app filed under this project inherits
	// (project_env.go): same AbilityRead/AbilityWrite boundary as the
	// project CRUD routes just above.
	mux.HandleFunc("GET /api/v1/projects/{id}/env", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProjectEnv)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/env", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSetProjectEnv)))

	// Secret-backed shared env vars at the project tier, mirroring the
	// organization/environment tiers' own four routes above.
	mux.HandleFunc("GET /api/v1/projects/{id}/env/all", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListProjectEnvAll)))
	mux.HandleFunc("GET /api/v1/projects/{id}/env/usage", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleProjectEnvUsage)))
	mux.HandleFunc("GET /api/v1/projects/{id}/env/secrets", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListProjectEnvSecretKeys)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/env/secrets/{key}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSetProjectEnvSecret)))
	mux.HandleFunc("POST /api/v1/projects/{id}/env/secrets/{key}/rotate", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.handleRotateProjectEnvSecret)))
	mux.HandleFunc("DELETE /api/v1/projects/{id}/env/secrets/{key}", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleDeleteProjectEnvSecret)))

	// Move an app or database into a project (project_id "" removes it): AbilityWrite, since
	// project membership is an organizational edit, not infrastructure placement.
	mux.HandleFunc("PUT /api/v1/apps/{name}/project", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppProject))
	mux.HandleFunc("PUT /api/v1/databases/{name}/project", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleSetDatabaseProject))

	// Set (or clear, with a nil body field) a database's resource limits:
	// databaseResource's own Resources field doc comment explains why
	// this is a dedicated route rather than folded into handleUpdateApp's
	// general-PUT equivalent, which has no database counterpart.
	// AbilityWrite, the same ordinary-config-edit sensitivity as the
	// project routes just above, not AbilityRoot: a resource cap is not
	// fleet-level placement.
	mux.HandleFunc("PUT /api/v1/databases/{name}/resources", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleSetDatabaseResources))

	// Minor and patch image change for a database, same data volume.
	// AbilityWriteSensitive: it restarts the database container.
	mux.HandleFunc("PUT /api/v1/databases/{name}/version", rt.requireAbilityForResource(AbilityWriteSensitive, databaseResourceFromPath, rt.handleSetDatabaseVersion))
}
