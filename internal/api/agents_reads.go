package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// agentRefusedReads names no app or database yet can return configuration, env, secret metadata, logs or data.
var agentRefusedReads = routeSet(
	"GET /api/v1/mobile/overview",
	"GET /api/v1/overview",
	// Siblings of these are refused too: history, config and run lists across apps.
	"GET /api/v1/deployments/calendar",
	"GET /api/v1/deployments/find",
	"GET /api/v1/incidents/{id}/postmortem/issues",
	"GET /api/v1/external-databases/{name}/backups",
	"GET /api/v1/functions/{name}/previews",
	"GET /api/v1/device-configs",
	"GET /api/v1/device-configs/{id}/versions",
	"GET /api/v1/release-groups",
	"GET /api/v1/release-groups/{name}/runs",
	"GET /api/v1/release-groups/{name}/runs/{id}",
	"GET /api/v1/attention/history",
	// Policy findings, waivers and project drills name apps in any environment.
	"GET /api/v1/deploy-policies/compliance",
	"GET /api/v1/deploy-policies/exceptions",
	"GET /api/v1/projects/{id}/drill-schedule",
	"GET /api/v1/projects/{id}/drills",
	"GET /api/v1/projects/{id}/drills/plan",
	"GET /api/v1/projects/{id}/drills/{drillId}",
	"GET /api/v1/network-devices/{id}/snmp",
	"GET /api/v1/network-devices/{id}/snmp/history",
	// These answer for apps, projects or people the agent was not given.
	"GET /api/v1/dns/zones/{zone}/leftovers",
	"GET /api/v1/domains/tls-report",
	"GET /api/v1/inventory/export",
	"GET /api/v1/images/keep",
	"GET /api/v1/jobs/health",
	"GET /api/v1/oncall/check",
	"GET /api/v1/oncall/schedules/{id}/check",
	"GET /api/v1/projects/{id}/environments/settings-diff",
	"GET /api/v1/recovery/interrupted",
	"GET /api/v1/stops",
	"GET /api/v1/updates/running-work",
	"GET /api/v1/status-page/subscribers",
	"GET /api/v1/pending-changes",
	"GET /api/v1/drift",
	"GET /api/v1/status-page/subscribers/export",
	"GET /api/v1/agents/{id}/budget",
	// Names every app's rules and how often they fired.
	"GET /api/v1/alert-history/tuning",
	"GET /api/v1/analysis/reports/{id}",
	"GET /api/v1/apps-autoscale",
	"GET /api/v1/apps-deploy-attempts",
	// Deploy markers and status of every app, production included.
	"GET /api/v1/fleet/health",
	"GET /api/v1/apps-feature-flags",
	"GET /api/v1/apps-form-submissions",
	"GET /api/v1/costs/export",
	// Per app memory use, refused like the app metrics list.
	"GET /api/v1/fleet-audit/memory-plan",
	"GET /api/v1/apps-metrics",
	"GET /api/v1/assets/buckets/{id}/assets",
	"GET /api/v1/assets/buckets/{id}/urls",
	"GET /api/v1/attention/feed",
	"GET /api/v1/backups",
	"GET /api/v1/backups/copies",
	"GET /api/v1/backups/drills",
	"GET /api/v1/backups/drills/{id}",
	"GET /api/v1/compose",
	"GET /api/v1/connections",
	"GET /api/v1/connections/compatible",
	"GET /api/v1/connections/{ref}",
	"GET /api/v1/deploy-approvals",
	"GET /api/v1/deploy-approvals/{id}",
	"GET /api/v1/deployments",
	"GET /api/v1/deployments/stream",
	"GET /api/v1/deployments/timeline",
	"GET /api/v1/deployments/{id}/explain",
	"GET /api/v1/deployments/{id}/phases",
	"GET /api/v1/deployments/{id}/timeline",
	"GET /api/v1/deployments/{id}/timeline/compare",
	"GET /api/v1/deployments/{id}/timeline/stream",
	"GET /api/v1/deploys/failed",
	"GET /api/v1/recovery",
	// These four answer for apps the agent was not given.
	"GET /api/v1/git-sources/health",
	"GET /api/v1/images/keep/job",
	"GET /api/v1/images/upstream",
	"GET /api/v1/schedules/pressure",
	"GET /api/v1/deploys/{id}/why",
	"GET /api/v1/deploys/{id}/ai-summary",
	"GET /api/v1/environments/{id}/clone/preview",
	"GET /api/v1/environments/{id}/env",
	"GET /api/v1/environments/{id}/env/all",
	"GET /api/v1/environments/{id}/env/secrets",
	"GET /api/v1/environments/{id}/env/usage",
	"GET /api/v1/events/changes",
	"GET /api/v1/export",
	"GET /api/v1/external-databases/{name}",
	"GET /api/v1/firewall/edge/bans",
	"GET /api/v1/firewall/edge/breakdown",
	"GET /api/v1/firewall/edge/scanners",
	"GET /api/v1/firewall/edge/traffic",
	"GET /api/v1/git-connections",
	"GET /api/v1/git-connections/{id}",
	"GET /api/v1/git-connections/{id}/access",
	"GET /api/v1/git-connections/{id}/branches",
	"GET /api/v1/git-providers",
	"GET /api/v1/git/repos",
	"GET /api/v1/git/repos/{owner}/{repo}/author",
	"GET /api/v1/git/repos/{owner}/{repo}/file",
	"GET /api/v1/git/repos/{owner}/{repo}/tree",
	"GET /api/v1/github-app/repos",
	"GET /api/v1/github-app/repos/{owner}/{repo}/branches",
	"GET /api/v1/iac/unmanaged",
	"GET /api/v1/imports/platform/databases/{name}",
	"GET /api/v1/incidents",
	"GET /api/v1/incidents/{id}",
	"GET /api/v1/incidents/{id}/case",
	"GET /api/v1/incidents/{id}/postmortem",
	"GET /api/v1/incidents/{id}/timeline",
	// The forwarding rows name the server's private network address.
	"GET /api/v1/ingress/forwarding",
	"GET /api/v1/jobs/runs/{id}",
	"GET /api/v1/log-archive/objects",
	"GET /api/v1/log-archive/objects/download",
	"GET /api/v1/logs/access",
	"GET /api/v1/logs/search",
	"GET /api/v1/logs/volume",
	"GET /api/v1/observability/errors",
	"GET /api/v1/observability/errors/causes",
	"GET /api/v1/mail/delivery",
	"GET /api/v1/logs/search/export",
	"GET /api/v1/mail/queue",
	"GET /api/v1/migration/apps/sessions/{id}/events",
	"GET /api/v1/migration/apps/sessions/{id}/exit-report",
	"GET /api/v1/migration/apps/sessions/{id}/items/{item}/cutover/plan",
	"GET /api/v1/migration/apps/sessions/{id}/items/{item}/cutover/runs/{run}",
	"GET /api/v1/models/{name}/logs",
	"GET /api/v1/models/{name}/logs/stream",
	"GET /api/v1/nas/snmp",
	"GET /api/v1/nas/snmp/health",
	"GET /api/v1/nas/snmp/history",
	"GET /api/v1/network/proxy/config",
	"GET /api/v1/organizations/{id}/activity",
	"GET /api/v1/organizations/{id}/env",
	"GET /api/v1/organizations/{id}/env/all",
	"GET /api/v1/organizations/{id}/env/secrets",
	"GET /api/v1/organizations/{id}/env/usage",
	"GET /api/v1/pages/{site}/deploys/{deployId}/logs",
	"GET /api/v1/plugins/{name}/panels/{panel}/data",
	// Findings name variables, hosts and ports of every app.
	"GET /api/v1/private-networks/addresses",
	// A move names every app and address it touches.
	"GET /api/v1/domains/moves",
	"GET /api/v1/domains/moves/{id}/progress",
	"GET /api/v1/projects/{id}/canvas-draft",
	"GET /api/v1/projects/{id}/canvas-layout",
	// Saved views are per user UI preferences like the canvas draft.
	"GET /api/v1/projects/{id}/canvas-views",
	// Groups reveal project structure and member names.
	"GET /api/v1/projects/{id}/groups",
	// Image jobs carry commands, variable names and output.
	"GET /api/v1/projects/{id}/image-jobs",
	"GET /api/v1/projects/{id}/image-jobs/{jobId}",
	// Scoped runs carry logs and artifacts like pipeline-runs; scoped definitions return raw YAML, possibly instance wide.
	"GET /api/v1/projects/{id}/scoped-pipeline-runs",
	"GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}",
	"GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/artifacts",
	"GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/artifacts/{aid}/download",
	"GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/logs",
	"GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}/logs/stream",
	"GET /api/v1/projects/{id}/scoped-pipelines",
	"GET /api/v1/projects/{id}/scoped-pipelines/{pname}",
	"GET /api/v1/projects/{id}/env",
	"GET /api/v1/projects/{id}/env/all",
	"GET /api/v1/projects/{id}/env/secrets",
	"GET /api/v1/projects/{id}/env/usage",
	"GET /api/v1/projects/{id}/environments/compare",
	"GET /api/v1/projects/{id}/export",
	"GET /api/v1/projects/{id}/restore-schedule",
	"GET /api/v1/projects/{id}/restore-points",
	"GET /api/v1/projects/{id}/restore-points/{pointId}",
	"GET /api/v1/registry-credentials/{id}/dockerhub",
	"GET /api/v1/registry-credentials/{id}/limits",
	"GET /api/v1/registry-credentials/{id}/repositories",
	"GET /api/v1/registry-credentials/{id}/tags",
	"GET /api/v1/search",
	"GET /api/v1/search/suggest",
	"GET /api/v1/server-links",
	"GET /api/v1/server-links/{id}",
	"GET /api/v1/server-links/{id}/status",
	"GET /api/v1/stacks/{name}",
	"GET /api/v1/stacks/{name}/plan-jobs/{id}",
	"GET /api/v1/stacks/{name}/revisions",
	"GET /api/v1/stacks/{name}/revisions/{n}",
	"GET /api/v1/stacks/{name}/revisions/{n}/diff",
	"GET /api/v1/stacks/{name}/sync",
	"GET /api/v1/static-sites/{name}/deploy-tokens",
	"GET /api/v1/static-sites/{name}/deploys/{deployId}/log",
	"GET /api/v1/static-sites/{name}/deploys/{deployId}/log/stream",
	"GET /api/v1/static-sites/{name}/submissions",
	"GET /api/v1/storage/buckets/{id}/objects",
	"GET /api/v1/storage/buckets/{id}/objects/download",
	"GET /api/v1/storage/buckets/{id}/unfinished",
	"GET /api/v1/storage/unsaved-data",
	"GET /api/v1/supply-chain/search",
	"GET /api/v1/unused-report",
	"GET /api/v1/updates/language-versions",
	"GET /api/v1/teams/{id}/events",
	"GET /api/v2/apps",
	"GET /metrics",
)

// agentOpenReads are reviewed plain reads that stay open to an agent without production reach.
var agentOpenReads = routeSet(
	"GET /api/v1/alert-history",
	"GET /api/v1/tls/trust/bundle.pem",
	"GET /api/v1/fleet-audit",
	"GET /api/v1/audit-log/anchor-key",
	"GET /api/v1/deploy-policies/signers",
	"GET /api/v1/deploy-policies/presets",
	"GET /api/v1/ai/usage",
	"GET /api/v1/deploy-freezes",
	"GET /api/v1/deploy-freezes/active",
	"GET /api/v1/deploy-freezes/{id}",
	"GET /api/v1/pipelines/cache-volumes",
	"GET /api/v1/projects/{id}/pipelines",
	"GET /api/v1/projects/{id}/artifact-retention",
	"GET /api/v1/projects/{id}/image-signing",
	"GET /api/v1/projects/{id}/supply-chain-policy",
	"GET /api/v1/projects/{id}/pipelines/{pname}",
	"GET /api/v1/auth/device/activity",
	"GET /api/v1/backup-targets",
	"GET /api/v1/backup-targets/field-descriptors",
	"GET /api/v1/backup-targets/local-status",
	"GET /api/v1/backup-targets/{id}",
	"GET /api/v1/backup-targets/{id}/encryption",
	"GET /api/v1/backups/copy-settings",
	"GET /api/v1/backups/coverage",
	"GET /api/v1/backups/fleet",
	"GET /api/v1/backups/health",
	"GET /api/v1/backups/posture",
	"GET /api/v1/backups/readiness",
	"GET /api/v1/backups/protect/plan",
	"GET /api/v1/cloudflare/zones/{zone}/dns",
	"GET /api/v1/cloudflare/zones/{zone}/dns/export",
	"GET /api/v1/cloudflare/tunnels",
	"GET /api/v1/cloudflare/tunnels/{id}/status",
	"GET /api/v1/backups/summary",
	"GET /api/v1/control-plane/runbook",
	"GET /api/v1/changelog",
	"GET /api/v1/cleanup/runs",
	"GET /api/v1/connections/catalog",
	"GET /api/v1/dashboards/{id}/export",
	"GET /api/v1/database-catalog",
	"GET /api/v1/database-engines",
	"GET /api/v1/database-engines/{id}/latest",
	"GET /api/v1/database-versions",
	"GET /api/v1/databases",
	"GET /api/v1/databases/upgrade-summary",
	"GET /api/v1/delivery-metrics",
	"GET /api/v1/deploy-policies",
	"GET /api/v1/deployments/summary",
	"GET /api/v1/dns/zones/{zone}/records/export",
	"GET /api/v1/dockerhub/search",
	"GET /api/v1/domains/automation/runs",
	"GET /api/v1/domains/export",
	"GET /api/v1/domains/{domain}/activity",
	"GET /api/v1/domains/{domain}/diagnose/stream",
	"GET /api/v1/environments",
	"GET /api/v1/environments/{id}/builders",
	"GET /api/v1/external-databases",
	"GET /api/v1/firewall/edge/audit",
	"GET /api/v1/iam/catalog",
	"GET /api/v1/imports/platform/databases",
	"GET /api/v1/log-archive/policies",
	"GET /api/v1/log-archive/runs",
	"GET /api/v1/log-drains/field-descriptors",
	"GET /api/v1/logs/queries",
	"GET /api/v1/logs/usage",
	"GET /api/v1/mail/backups",
	"GET /api/v1/mail/backup-schedule",
	"GET /api/v1/migration/apps/sessions/{id}/items/{item}/cutover/runs",
	"GET /api/v1/model-catalog",
	"GET /api/v1/models/{name}/engine-metrics",
	"GET /api/v1/network/topology",
	"GET /api/v1/pipeline-runs",
	"GET /api/v1/pipelines/oidc",
	"GET /api/v1/pipelines/schema",
	"GET /api/v1/pipelines/summary",
	"GET /api/v1/pipelines/templates",
	"GET /api/v1/pipelines/templates/{id}",
	"GET /api/v1/project-templates",
	"GET /api/v1/environments/{id}/defaults",
	"GET /api/v1/environments/{id}/quota",
	"GET /api/v1/environments/{id}/promotions",
	"GET /api/v1/projects/{id}/environments/promote-preview",
	"GET /api/v1/apps/{name}/drift",
	"GET /api/v1/projects",
	"GET /api/v1/projects/{id}",
	"GET /api/v1/projects/{id}/apps",
	"GET /api/v1/projects/{id}/databases",
	"GET /api/v1/projects/{id}/environments",
	"GET /api/v1/projects/{id}/quota",
	"GET /api/v1/projects/{id}/services",
	"GET /api/v1/projects/{id}/topology",
	"GET /api/v1/search/saved",
	"GET /api/v1/service-map",
	"GET /api/v1/settings/auth/code-login",
	"GET /api/v1/settings/database-upgrades",
	"GET /api/v1/settings/deploy-freeze",
	"GET /api/v1/settings/deploy-url-copies",
	"GET /api/v1/settings/secret-providers",
	"GET /api/v1/settings/traffic-export/sinks",
	"GET /api/v1/settings/traffic-export/sinks/{id}",
	"GET /api/v1/settings/traffic-export/status",
	"GET /api/v1/shell",
	"GET /api/v1/shell/live",
	"GET /api/v1/home/bundle",
	"GET /api/v1/stack-templates",
	"GET /api/v1/stack-templates/{id}",
	"GET /api/v1/stacks",
	"GET /api/v1/static-sites/{name}/deploys",
	"GET /api/v1/status-page/uptime-report",
	"GET /api/v1/storage-env-keys",
	"GET /api/v1/system/control-plane-dr",
	"GET /api/v1/system/control-plane-dr/gameday",
	"GET /api/v1/system/control-plane-dr/backups",
	"GET /api/v1/system/control-plane-dr/restore-plan",
	"GET /api/v1/docker/health",
	"GET /api/v1/system/control-plane-health",
	"GET /api/v1/system/disk/history",
	"GET /api/v1/system/disk/map",
	"GET /api/v1/nodes/{id}/app-usage",
	"GET /api/v1/system/doctor/stream",
	"GET /api/v1/system/janitor/runs",
	"GET /api/v1/system/secrets/binding",
	"GET /api/v1/tags/{id}/databases",
	"GET /api/v1/topology",
	"GET /api/v1/updates/history",
	"GET /api/v1/updates/self-upgrade/plan",
	"GET /api/v1/usage/report",
	"GET /api/v2/databases",
	// Plain reads (schedules, alert routing, previews, views, overviews) that agents may read through MCP tools.
	"GET /api/v1/alert-coverage",
	"GET /api/v1/reliability-report",
	"GET /api/v1/alert-defaults",
	"GET /api/v1/alert-defaults/cert-expiry/email",
	"GET /api/v1/alert-defaults/digest-preview",
	"GET /api/v1/alert-defaults/settings",
	"GET /api/v1/alert-maintenance-windows",
	"GET /api/v1/alert-routes",
	"GET /api/v1/alert-routes/preview",
	"GET /api/v1/alert-silences",
	"GET /api/v1/alert-silences/preview",
	"GET /api/v1/alert-templates",
	"GET /api/v1/apps/sleep/overview",
	"GET /api/v1/cdn/overview",
	"GET /api/v1/cloudflare/overview",
	"GET /api/v1/dns/health-checks",
	"GET /api/v1/domains/parked/retention",
	"GET /api/v1/domains/{domain}/changes",
	"GET /api/v1/health-presets",
	"GET /api/v1/oncall/schedules",
	"GET /api/v1/oncall/schedules/{id}",
	"GET /api/v1/preview-groups",
	"GET /api/v1/previews",
	"GET /api/v1/saved-views",
	"GET /api/v1/scheduled-maintenance",
	// The handler leaves out problems and incidents for agents without production reach.
	"GET /api/v1/server-context",
	"GET /api/v1/schedules",
	"GET /api/v1/settings/previews/domain/status",
	"GET /api/v1/sleep/overview",
	"GET /api/v1/sleep/schedules",
	"GET /api/v1/static-sites/{name}/previews",
	"GET /api/v1/status-page/groups",
	"GET /api/v1/status-page/preview",
	"GET /api/v1/updates/schedule",
)

func routeSet(patterns ...string) map[string]bool {
	// ref: 8b24fdc57c94
	out := make(map[string]bool, len(patterns))
	for _, p := range patterns {
		out[p] = true
	}
	return out
}

// readTarget is the app or database a read route declares through its {name} parameter, in either API version.
func readTarget(pattern string) string {
	return routeTarget(strings.Replace(pattern, " /api/v2/", " /api/v1/", 1))
}

// agentReadRefusal decides a read for an agent without production reach. A sensitive read passes only
// on an existing non-production app or database; elsewhere it needs an explicit open entry.
func (rt *Router) agentReadRefusal(ctx context.Context, req agentRequest) (string, error) {
	sensitive := req.Ability != AbilityRead
	kind := readTarget(req.Pattern)
	if kind == "" {
		if agentRefusedReads[req.Pattern] || (sensitive && !agentOpenReads[req.Pattern]) {
			return msgAgentNoProduction, nil
		}
		return "", nil
	}
	if sensitive {
		exists, err := rt.agentTargetExists(ctx, kind, req.ResourceName)
		if err != nil {
			return "", err
		}
		if !exists {
			return msgAgentNoProduction, nil
		}
	}
	env, err := rt.agentEnvironmentKind(ctx, kind, req.ResourceName)
	if err != nil {
		return "", err
	}
	if env == agentProductionEnvKind {
		return msgAgentNoProduction, nil
	}
	return "", nil
}

// callerTokenRecord returns the token behind a bearer or pinned session caller with its agent bound, or nil for a user.
func (rt *Router) callerTokenRecord(r *http.Request) (*store.APIToken, error) {
	if pinned, ok := rt.currentPinnedSession(r); ok {
		if found, hit := rt.pinnedTokenFor(r); hit {
			return found, nil
		}
		found, err := rt.tokens.GetAPITokenByID(r.Context(), pinned.userID)
		if err != nil {
			return nil, err
		}
		return found, rt.bindAgent(r.Context(), found)
	}
	rec, _ := r.Context().Value(tokenIdentityKey{}).(*store.APIToken)
	return rec, nil
}

// agentMayReadDatabase is agentMayReachDatabase for a sensitive read.
func (rt *Router) agentMayReadDatabase(r *http.Request, name string) bool {
	return rt.agentMayReachDatabase(r, AbilityReadSensitive, name)
}

// agentMayReachDatabase applies the AI control and production gates to a database that is not the route's {name}.
// Callers that are not agents pass; a failed lookup refuses.
func (rt *Router) agentMayReachDatabase(r *http.Request, ability, name string) bool {
	rec, err := rt.callerTokenRecord(r)
	if err == nil && (rec == nil || rec.AgentName == "" || rt.aiControl == nil) {
		return true
	}
	var reason string
	if err == nil {
		req := newAgentRequest(r, ability)
		req.ResourceKind, req.ResourceName = "database", name
		// The gates read the kind from the pattern, and the route's own gate already applied any task pass.
		if routeTarget(req.Pattern) != "database" {
			req.Pattern = req.Method + " /api/v1/databases/{name}"
		}
		req.PassChecked = true
		reason, err = rt.agentAccessRefusal(r.Context(), rec, req)
	}
	if err != nil {
		rt.logger.Error("api: agent database gate failed", slog.String("name", name), slog.Any("error", err))
		return false
	}
	return reason == ""
}

// agentMayActOnApps applies the agent limits a direct call to pattern with ability would meet, once per app.
// Callers that are not agents pass; a failed lookup refuses.
func (rt *Router) agentMayActOnApps(r *http.Request, ability, pattern string, apps ...string) (bool, error) {
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		return false, fmt.Errorf("resolve caller token: %w", err)
	}
	if rec == nil || rec.AgentName == "" || rt.aiControl == nil {
		return true, nil
	}
	for _, app := range apps {
		req := agentRequest{Ability: ability, Method: r.Method, Path: routePath(pattern), Pattern: pattern, ResourceKind: "app", ResourceName: app}
		reason, err := rt.agentAccessRefusal(r.Context(), rec, req)
		if err != nil {
			return false, fmt.Errorf("agent access: %w", err)
		}
		if reason != "" {
			return false, nil
		}
	}
	return true, nil
}

// restrictedAgent returns the caller's token record when it is an agent without production reach.
// A lookup failure returns an empty record that is treated as restricted.
func (rt *Router) restrictedAgent(r *http.Request) (*store.APIToken, bool) {
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		return &store.APIToken{}, true
	}
	if rec == nil || rec.AgentID == "" || rec.AgentProduction {
		return nil, false
	}
	return rec, true
}

// agentMayDisclose reports whether this request may add sensitive detail for the given token.
func (rt *Router) agentMayDisclose(r *http.Request, rec *store.APIToken) bool {
	if rec.AgentID == "" {
		return false
	}
	reason, err := rt.agentProductionRefusal(r.Context(), rec, newAgentRequest(r, AbilityReadSensitive))
	return err == nil && reason == ""
}

// redactProductionApps drops configuration from production apps listed to an agent without production reach.
func (rt *Router) redactProductionApps(r *http.Request, apps []appListResource) error {
	if _, restricted := rt.restrictedAgent(r); !restricted {
		return nil
	}
	kinds, err := rt.agentAppEnvironmentKinds(r.Context(), apps)
	if err != nil {
		return err
	}
	for i := range apps {
		kind := kinds[apps[i].Name]
		if kind != agentProductionEnvKind {
			continue
		}
		a := &apps[i].appResource
		a.Env, a.EnvMeta, a.SecretEnv, a.VaultEnv, a.DatabaseEnv = nil, nil, nil, nil, nil
		a.Command, a.Hooks, a.Labels, a.LogDrain, a.PreviewEnvOverrides = nil, nil, nil, nil, nil
	}
	return nil
}

// appEnvironmentBatcher resolves the environment tags of many apps in one query.
type appEnvironmentBatcher interface {
	EnvironmentRefsOfApps(ctx context.Context, names []string) (map[string]*store.EnvironmentRef, error)
}

// agentAppEnvironmentKinds maps each listed app to its environment kind with one lookup per page.
func (rt *Router) agentAppEnvironmentKinds(ctx context.Context, apps []appListResource) (map[string]string, error) {
	out := make(map[string]string, len(apps))
	b, ok := rt.aiControl.(appEnvironmentBatcher)
	if !ok {
		for _, a := range apps {
			kind, err := rt.agentEnvironmentKind(ctx, "app", a.Name)
			if err != nil {
				return nil, err
			}
			out[a.Name] = kind
		}
		return out, nil
	}
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = a.Name
	}
	refs, err := b.EnvironmentRefsOfApps(ctx, names)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if ref := refs[n]; ref != nil && ref.Kind != "" {
			out[n] = ref.Kind
		} else {
			out[n] = aiControlKindCustom
		}
	}
	return out, nil
}
