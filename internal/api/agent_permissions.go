package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	msgAgentOutOfScope      = "agent writes are limited to the projects in agent.write_projects"
	msgAgentNoApprovals     = "this action needs a person's approval and approvals are unavailable, so it is refused"
	agentKindDestructive    = "destructive"
	agentProjectRoutePrefix = "/api/v1/projects/{id}/"
)

// destructiveVerbs match words of a route's last segment, so a new route of the same kind is gated by default.
var destructiveVerbs = []string{
	"abort", "apply", "bulk", "cancel", "canary", "clear", "delete", "drain", "gc", "move", "promote", "prune",
	"purge", "remove", "reset", "restore", "revoke", "rollback", "rotate", "stop", "sweep", "teardown", "unbind", "wipe",
}

// agentHostRoutes change the server, a volume, an index or saved data as root under a name no verb above matches.
var agentHostRoutes = []string{
	// A rehearsal restores a backup; sandbox calls spend money, run code or publish ports.
	"POST /api/v1/databases/{name}/upgrade-rehearsal",
	"POST /api/v1/sandbox/accounts",
	"POST /api/v1/sandbox/accounts/{id}/boxes",
	"POST /api/v1/sandbox/accounts/{id}/boxes/{box}/exec",
	"POST /api/v1/sandbox/accounts/{id}/boxes/{box}/fork",
	"POST /api/v1/sandbox/accounts/{id}/boxes/{box}/pause",
	"POST /api/v1/sandbox/accounts/{id}/boxes/{box}/ports",
	"POST /api/v1/sandbox/accounts/{id}/boxes/{box}/resume",
	"POST /api/v1/sandbox/accounts/{id}/boxes/{box}/snapshots",
	// A standing approval runs the fix later with no hold of its own.
	"PUT /api/v1/fixes/standing",
	"POST /api/v1/apps/{name}/volumes/{volume}/owner",
	"POST /api/v1/databases/{name}/index-fixes",
	"POST /api/v1/databases/{name}/index-fixes/{id}/undo",
	// A re-enroll token undoes a certificate revocation.
	"POST /api/v1/nodes/{id}/reenroll-token",
	"POST /api/v1/nodes/join-tokens",
	"POST /api/v1/nodes/{id}/disk/grow",
	"POST /api/v1/nodes/{id}/gpu-setup",
	"POST /api/v1/nodes/{id}/baseline/accept",
	"PUT /api/v1/nodes/{id}/patch/window",
	"POST /api/v1/cleanup/{id}/run",
	"PUT /api/v1/cleanup/{id}/mode",
	"POST /api/v1/system/host-actions/power",
	"POST /api/v1/system/host-actions/ssh",
	"POST /api/v1/system/host-actions/ssh/confirm",
	"POST /api/v1/system/host-actions/docker",
	"POST /api/v1/system/host-actions/docker/revert",
	"POST /api/v1/nodes/{id}/accounts/actions",
	"PUT /api/v1/nodes/{id}/bmc",
	"POST /api/v1/nodes/{id}/bmc/power",
	"POST /api/v1/nodes/{id}/disks/{disk}/format",
	"POST /api/v1/nodes/{id}/disk-health/{disk}/self-test",
	"PUT /api/v1/nodes/{id}/patch-safety",
	"POST /api/v1/nodes/{id}/runtime-update",
	"POST /api/v1/nodes/{id}/storage-pools/scrub",
	"POST /api/v1/nodes/{id}/threats/actions",
	"POST /api/v1/databases/{name}/maintenance",
	"POST /api/v1/apps/{name}/sqlite-move/rehearse",
	"POST /api/v1/apps/{name}/sqlite-move/switch",
	"POST /api/v1/apps/{name}/sqlite-move/undo",
	"POST /api/v1/apps/{name}/commands/{command}/run",
	"PUT /api/v1/apps/{name}/deploy-gate",
	"POST /api/v1/images/upload",
	"POST /api/v1/storage/buckets/{id}/copy",
	"POST /api/v1/network/port-mapping",
	"POST /api/v1/domains/{domain}/firewall-fix",
	// Save a repository to fetch from, run its check in a container, and call a named address that is then saved.
	agentProxyRepoRoute,
	"POST /api/v1/proxy-repos/{name}/check",
	"POST /api/v1/system/proxy-integration/check",
	// Start a container on the public ports, and rewrite a live route to ask for a certificate again.
	agentProxyInstallRoute,
	agentProxyVerifyRoute,
	"POST /api/v1/reverse-dns",
	"POST /api/v1/proxmox/backups",
	// Commands, raw data writes and provider power actions; a scheduled command is exec too.
	"POST /api/v1/system/orphans/reap",
	"POST /api/v1/system/volumes/orphaned/cleanup",
	"POST /api/v1/system/janitor/run",
	"POST /api/v1/system/disk-autopilot/run",
	"POST /api/v1/system/telemetry/storage/reclaim",
	"POST /api/v1/system/restart",
	"POST /api/v1/updates/self-upgrade",
	"POST /api/v1/updates/self-upgrade/attempts/{id}/fix",
	"POST /api/v1/updates/self-upgrade/attempts/{id}/retry",
	"POST /api/v1/databases/{name}/query/write",
	"POST /api/v1/databases/{name}/redis/write",
	"POST /api/v1/databases/{name}/tables/{schema}/{table}/rows/edit",
	"POST /api/v1/databases/{name}/tables/{schema}/{table}/rows/import",
	"POST /api/v1/databases/{name}/import",
	"POST /api/v1/databases/{name}/major-upgrade",
	"POST /api/v1/databases/{name}/sql-schedules/write",
	"POST /api/v1/apps/{name}/exec",
	"POST /api/v1/apps/{name}/debug-copies",
	"PUT /api/v1/apps/{name}/container-files",
	"POST /api/v1/apps/{name}/scheduled-tasks",
	"PUT /api/v1/apps/{name}/scheduled-tasks/{id}",
	"POST /api/v1/apps/{name}/jobs",
	"PUT /api/v1/apps/{name}/jobs/{id}",
	"PUT /api/v1/apps/{name}/commands/{command}",
	"POST /api/v1/jobs/runs",
	// A rerun can carry its own command and env, like a one-off run.
	"POST /api/v1/apps/{name}/jobs/{id}/runs/{run}/rerun",
	"POST /api/v1/apps/{name}/scheduled-tasks/{id}/runs/{run}/rerun",
	agentRehearsalRoute,
	// Policy bypasses, recorded server state, queue retries and who may connect to a domain.
	"POST /api/v1/deploy-policies/exceptions",
	"POST /api/v1/time-machine",
	"PATCH /api/v1/time-machine/{id}",
	"POST /api/v1/time-machine/{id}/plan",
	"POST /api/v1/apps/{name}/queues/{database}/{queue}/retry",
	"PUT /api/v1/apps/{name}/domains/{domain}/client-certificate",
	"PUT /api/v1/apps/{name}/domains/{domain}/key-gate",
	"DELETE /api/v1/apps/{name}/domains/{domain}/key-gate",
	"POST /api/v1/apps/{name}/domains/{domain}/api-keys",
	"POST /api/v1/apps/{name}/domains/{domain}/api-keys/{id}/rotate",
	// Turns on questions that read a database's contents.
	"PUT /api/v1/databases/{name}/ask",
	"POST /api/v1/hetzner/servers/{id}/actions/{action}",
	"POST /api/v1/digitalocean/droplets/{id}/actions/{action}",
	"PUT /api/v1/hetzner/firewalls/{id}/rules",
	"PUT /api/v1/digitalocean/firewalls/{id}/rules",
	"POST /api/v1/cloud-accounts/{id}/aws/ssm/commands",
	"POST /api/v1/cloud-accounts/{id}/aws/ssm/sessions",
	// Binding a sign-in identity changes who can reach an account.
	"POST /api/v1/sso/saml/connections/{id}/identities",
	// Pausing stops scheduled backups.
	"POST /api/v1/databases/{name}/backup-schedule/pause",
	"POST /api/v1/apps/{name}/volumes/{volume}/backup-schedule/pause",
	"POST /api/v1/apps/{name}/compose-db-services/{service}/backup-schedule/pause",
}

// agentRehearsalRoute is held unless the request rehearses the app exactly as it is saved.
const agentRehearsalRoute = "POST /api/v1/apps/{name}/migration-rehearsals"

// agentRunsSavedCommand reports a rehearsal of the app's own command, current version and full env.
// A body it cannot read counts as a change to them.
func (rt *Router) agentRunsSavedCommand(req agentRequest, r *http.Request) bool {
	if req.Pattern != agentRehearsalRoute {
		return false
	}
	body, err := rt.peekBody(r)
	if err != nil {
		return false
	}
	var rehearsal migrationRehearsalRequest
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&rehearsal); err != nil {
		return false
	}
	return strings.TrimSpace(rehearsal.Command) == "" && rehearsal.Image == "" && rehearsal.DeployID == "" && len(rehearsal.SkipEnv) == 0
}

const (
	agentProxyRepoRoute = "POST /api/v1/proxy-repos"
	// agentProxyInstallRoute is held unless the body asks only for the plan.
	agentProxyInstallRoute = "POST /api/v1/system/proxy-integration/install"
	// agentProxyVerifyRoute is held only when it retries a certificate.
	agentProxyVerifyRoute = "POST /api/v1/system/proxy-integration/verify"
)

// agentProxyUnchanged reports a proxy call that only plans or checks. A body it cannot read counts as a real change.
func (rt *Router) agentProxyUnchanged(req agentRequest, r *http.Request) bool {
	switch req.Pattern {
	case agentProxyVerifyRoute:
		return !proxyCertRetryAsked(r)
	case agentProxyInstallRoute:
		body, err := rt.peekBody(r)
		if err != nil {
			return false
		}
		var install proxyInstallRequest
		if err := json.NewDecoder(bytes.NewReader(body)).Decode(&install); err != nil {
			return false
		}
		return !install.Confirm
	}
	return false
}

// agentPreviewRoutes take dry_run in the body; the value is what a missing field means there.
var agentPreviewRoutes = map[string]bool{
	"POST /api/v1/databases/{name}/tables/{schema}/{table}/rows/edit": false,
	"POST /api/v1/hetzner/servers/{id}/actions/{action}":              false,
	"POST /api/v1/digitalocean/droplets/{id}/actions/{action}":        false,
	"POST /api/v1/cleanup/{id}/run":                                   false,
	"POST /api/v1/system/host-actions/power":                          true,
	"POST /api/v1/system/host-actions/ssh":                            true,
	"POST /api/v1/system/host-actions/docker":                         true,
}

// agentPreviewOnly reports a request that only plans. A body it cannot read counts as a real change.
func (rt *Router) agentPreviewOnly(req agentRequest, r *http.Request) bool {
	dry, ok := agentPreviewRoutes[req.Pattern]
	if !ok {
		return false
	}
	body, err := rt.peekBody(r)
	if err != nil {
		return false
	}
	// Decoded the way the handlers do it, so both read the same dry_run.
	var gate struct {
		DryRun *bool `json:"dry_run"`
	}
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&gate); err != nil {
		return false
	}
	if gate.DryRun != nil {
		dry = *gate.DryRun
	}
	return dry
}

func routePath(pattern string) string {
	// ref: cdb24c8cd8b9
	_, path, _ := strings.Cut(pattern, " ")
	return path
}

func isDestructiveAgentRequest(req agentRequest) bool {
	switch {
	case req.Method == http.MethodGet || req.Method == http.MethodHead || req.Ability == AbilityRead:
		return false
	case req.Method == http.MethodDelete:
		return true
	case slices.Contains(agentHostRoutes, req.Pattern):
		return true
	}
	path := routePath(req.Pattern)
	last := path[strings.LastIndex(path, "/")+1:]
	return slices.ContainsFunc(strings.Split(last, "-"), func(w string) bool { return slices.Contains(destructiveVerbs, w) })
}

// agentScopeRefusal refuses a change outside the writable projects. Anything whose project cannot be told is refused.
func (rt *Router) agentScopeRefusal(ctx context.Context, req agentRequest) (string, error) {
	if rt.runtimeSettings == nil || req.Method == http.MethodGet || req.Method == http.MethodHead ||
		req.Ability == AbilityRead || req.Ability == AbilityReadSensitive {
		return "", nil
	}
	scope, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyAgentWriteScope)
	if err != nil {
		return "", err
	}
	if scope != runtimesettings.AgentWriteScopeProjects {
		return "", nil
	}
	project, err := rt.agentTargetProject(ctx, req)
	if err != nil {
		return "", err
	}
	if project == "" || !slices.Contains(rt.runtimeSettings.List(ctx, runtimesettings.KeyAgentWriteProjects), project) {
		return msgAgentOutOfScope, nil
	}
	return "", nil
}

// agentTargetProject is the project a change lands in, or "" for routes that name none or take the target from the body.
func (rt *Router) agentTargetProject(ctx context.Context, req agentRequest) (string, error) {
	path := routePath(req.Pattern)
	if strings.HasPrefix(path, agentProjectRoutePrefix) {
		if strings.HasSuffix(path, "/move") || strings.HasSuffix(path, "/promote") {
			return "", nil
		}
		return req.ProjectPathID, nil
	}
	kind := routeTarget(req.Pattern)
	if kind == "" || slices.Contains(agentBodyTargetRoutes, req.Pattern) && !slices.Contains(agentProjectMoveRoutes, req.Pattern) {
		return "", nil
	}
	lookup := rt.aiControl.EnvironmentOfApp
	if kind == "database" {
		lookup = rt.aiControl.EnvironmentOfDatabase
	}
	ref, err := lookup(ctx, req.ResourceName)
	if err != nil || ref == nil {
		return "", err
	}
	return ref.ProjectID, nil
}

// agentHoldKey ties a one time approval to one agent, or to one token when the agent is only a label.
func agentHoldKey(rec *store.APIToken) string {
	if rec.AgentID != "" {
		return rec.AgentID
	}
	return "token:" + rec.ID
}

// agentNeedsApproval reports whether the server or this token wants a person for destructive changes. The token
// setting is checked here too, because a caller that skips the MCP tools never meets their question.
func (rt *Router) agentNeedsApproval(ctx context.Context, rec *store.APIToken) (bool, error) {
	if s := rt.tokenConfirmDB(); s != nil {
		if required, err := s.GetAPITokenConfirm(ctx, rec.ID); required || err != nil {
			return required, err
		}
	}
	if rt.runtimeSettings == nil {
		return false, nil
	}
	on, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyAgentDestructiveApproval)
	return on == "true", err
}

// agentDestructiveHold parks a destructive agent request until a person approves it. handled is false when it does not apply.
func (rt *Router) agentDestructiveHold(ctx context.Context, rec *store.APIToken, req agentRequest, r *http.Request) (bool, agentBudgetVerdict, error) {
	if !isDestructiveAgentRequest(req) || rt.agentPreviewOnly(req, r) || rt.agentRunsSavedCommand(req, r) || rt.agentProxyUnchanged(req, r) {
		return false, agentBudgetVerdict{}, nil
	}
	needed, err := rt.agentNeedsApproval(ctx, rec)
	if err != nil {
		return true, agentBudgetVerdict{}, err
	}
	if !needed {
		return false, agentBudgetVerdict{}, nil
	}
	if rt.deployApprovals == nil {
		return true, agentBudgetVerdict{Reason: msgAgentNoApprovals}, nil
	}
	kind := agentActionKind(req)
	if kind == "" {
		kind = agentKindDestructive
	}
	reason := "destructive action, a person must approve it"
	if req.Pattern == agentProxyRepoRoute {
		reason += ". Once saved, later interval and webhook checks fetch this repository and run without further approval"
	}
	verdict, err := rt.holdOrRelease(ctx, rec, req, r, kind, reason)
	return true, verdict, err
}
