package api

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

// AIAssistantTokenName and AIAssistantAgentName identify the internal token the in-app assistant holds.
const (
	AIAssistantTokenName = "AI Assistant (internal)"
	AIAssistantAgentName = "ai-assistant"
)

const (
	aiControlCacheTTL   = 5 * time.Second
	aiControlKindCustom = "custom"

	msgAgentDisabled    = "agent access is disabled by an administrator"
	msgAgentModeLimit   = "agent access is limited by the current AI control mode"
	msgAgentEnvLimit    = "agent access is not allowed in this environment"
	msgAgentNoPosture   = "agents cannot read the instance encryption view"
	msgAgentNoApprove   = "agents cannot decide approvals, a human must"
	msgAgentNoSelfAdmin = "agents cannot change AI control settings"
	msgAgentNoSafety    = "agents cannot change safety runtime settings"
	msgAgentNoLift      = "agents cannot lift or change a human safeguard"
	msgAgentNoAccounts  = "agents cannot create or raise accounts"
)

// agentRefusedRoutes are human sign-offs and safeguard changes, keyed by mux pattern so no path spelling can slip past.
var agentRefusedRoutes = refusedRoutes(map[string][]string{
	msgAgentNoPosture: {"GET /api/v1/security/encryption"},
	// A new or raised account could then decide the agent's own held actions.
	msgAgentNoAccounts: {
		"POST /api/v1/auth/users",
		"PUT /api/v1/users/{id}/abilities",
		"PUT /api/v1/users/{id}/role",
		"POST /api/v1/users/{id}/enable",
		"POST /api/v1/teams/{id}/invites",
		"POST /api/v1/sso/scim/tokens",
		"POST /api/v1/sso/scim/tokens/{id}/rotate",
		"POST /api/v1/users/{id}/2fa/reset",
		"PUT /api/v1/teams/{id}/members/{user}",
		// A new identity provider or mapping can mint an admin sign-in.
		"POST /api/v1/sso/saml/connections",
		"PUT /api/v1/sso/saml/connections/{id}",
		"POST /api/v1/sso/saml/connections/{id}/metadata",
		"PUT /api/v1/sso/oidc/{provider}",
		"PUT /api/v1/sso/group-mappings",
		"PUT /api/v1/sso/settings",
		"PUT /api/v1/settings/oauth/{provider}",
		// Mail and public address settings decide where a reset link goes; roles and IAM raise accounts.
		"PUT /api/v1/settings/email",
		"POST /api/v1/settings/email/providers",
		"PUT /api/v1/settings/email/providers/{id}",
		"POST /api/v1/settings/email/providers/{id}/promote",
		"PUT /api/v1/settings/dashboard-url",
		"PUT /api/v1/settings/ingress",
		"POST /api/v1/settings/ingress/https",
		"POST /api/v1/setup/access/apply",
		"POST /api/v1/settings/dashboard-tunnel",
		"PUT /api/v1/mail/templates/{key}",
		"PUT /api/v1/mail/layout",
		"POST /api/v1/roles",
		"PUT /api/v1/roles/{id}",
		"PUT /api/v1/users/{id}/environment-grants",
		"PUT /api/v1/users/{id}/password-change-required",
		"PUT /api/v1/settings/auth/code-login",
		"POST /api/v1/teams/{id}/transfer",
		"POST /api/v1/iam/policies",
		"PUT /api/v1/iam/policies/{id}",
		"DELETE /api/v1/iam/policies/{id}",
		"POST /api/v1/iam/policies/{id}/attachments",
		"DELETE /api/v1/iam/policies/{id}/attachments/{principal_type}/{principal_id}",
		"POST /api/v1/iam/policy-templates/{id}/apply",
		"POST /api/v1/auth/sign-in-requests/codes/{id}/reveal",
	},
	msgAgentNoApprove: {
		"POST /api/v1/deploy-approvals/{id}/approve",
		"POST /api/v1/deploy-approvals/batches/{batch}/approve",
		"POST /api/v1/apps/{name}/repairs/{id}/approve",
		"POST /api/v1/apps/{name}/repo-fix/pull-request",
		"POST /api/v1/apps/{name}/language-version/pull-request",
		"POST /api/v1/deploy-approvals/{id}/reject",
		"POST /api/v1/apps/{name}/pipeline-runs/{id}/approvals/{approval}",
		"POST /api/v1/apps/{name}/pipeline-runs/{id}/hold",
		"POST /api/v1/apps/{name}/previews/{number}/approve",
		"POST /api/v1/stacks/{name}/revisions/{n}/approve",
		"POST /api/v1/stacks/{name}/revisions/{n}/reject",
		"POST /api/v1/plugins/{name}/approve",
		"POST /api/v1/templates/sources/{name}/templates/{id}/approve",
		"POST /api/v1/auth/login-approvals/{id}/approve",
		"POST /api/v1/auth/login-approvals/{id}/deny",
		"POST /api/v1/auth/device/{user_code}/approve",
		"POST /api/v1/auth/device/{user_code}/deny",
		"POST /api/v1/agents/sign-in/requests/{user_code}/approve",
		"POST /api/v1/agents/sign-in/requests/{user_code}/deny",
		"POST /api/v1/mcp/oauth/consent/{id}/approve",
		"POST /api/v1/mcp/oauth/consent/{id}/deny",
		"POST /api/v1/ai/sessions/{id}/confirmations/{confirmation_id}",
	},
	// An account an agent creates or raises would let it sign in as a person.
	msgAgentNoAccounts: {
		"POST /api/v1/auth/users",
		"PUT /api/v1/users/{id}/abilities",
		"PUT /api/v1/users/{id}/role",
		"POST /api/v1/users/{id}/enable",
		"POST /api/v1/users/{id}/2fa/reset",
		"PUT /api/v1/teams/{id}/members/{user}",
		"POST /api/v1/teams/{id}/invites",
		"POST /api/v1/teams/{id}/invites/{invite}/resend",
		"POST /api/v1/sso/scim/tokens",
		"POST /api/v1/sso/scim/tokens/{id}/rotate",
		"POST /api/v1/sso/saml/connections",
		"PUT /api/v1/sso/saml/connections/{id}",
		"DELETE /api/v1/sso/saml/connections/{id}",
		"POST /api/v1/sso/saml/connections/{id}/metadata",
		"PUT /api/v1/sso/oidc/{provider}",
		"PUT /api/v1/sso/group-mappings",
		"PUT /api/v1/sso/settings",
		"PUT /api/v1/settings/oauth/{provider}",
		// Mail and public address settings decide where a reset link goes; roles and IAM raise accounts.
		"PUT /api/v1/settings/email",
		"POST /api/v1/settings/email/providers",
		"PUT /api/v1/settings/email/providers/{id}",
		"POST /api/v1/settings/email/providers/{id}/promote",
		"PUT /api/v1/settings/dashboard-url",
		"PUT /api/v1/settings/ingress",
		"POST /api/v1/settings/ingress/https",
		"POST /api/v1/system/proxy-integration/setup",
		"PUT /api/v1/settings/proxy-integration",
		"POST /api/v1/setup/access/apply",
		"POST /api/v1/settings/dashboard-tunnel",
		"PUT /api/v1/mail/templates/{key}",
		"PUT /api/v1/mail/layout",
		"POST /api/v1/roles",
		"PUT /api/v1/roles/{id}",
		"PUT /api/v1/users/{id}/environment-grants",
		"PUT /api/v1/users/{id}/password-change-required",
		"PUT /api/v1/settings/auth/code-login",
		"POST /api/v1/teams/{id}/transfer",
		"POST /api/v1/iam/policies",
		"PUT /api/v1/iam/policies/{id}",
		"DELETE /api/v1/iam/policies/{id}",
		"POST /api/v1/iam/policies/{id}/attachments",
		"DELETE /api/v1/iam/policies/{id}/attachments/{principal_type}/{principal_id}",
		"POST /api/v1/iam/policy-templates/{id}/apply",
		"POST /api/v1/auth/sign-in-requests/codes/{id}/reveal",
	},
	msgAgentNoLift: {
		"PUT /api/v1/apps/{name}/supply-chain",
		"PUT /api/v1/settings/supply-chain",
		"POST /api/v1/apps/{name}/supply-chain/override",
		"POST /api/v1/apps/{name}/supply-chain/exceptions",
		"PUT /api/v1/apps/{name}/deploy-freeze",
		"PUT /api/v1/settings/deploy-freeze",
		"PUT /api/v1/settings/vacation-freeze",
		"DELETE /api/v1/settings/vacation-freeze",
		"PUT /api/v1/apps/{name}/publish-lock",
		"DELETE /api/v1/apps/{name}/publish-lock",
		"PUT /api/v1/agents/{id}/budget",
		"PUT /api/v1/apps/{name}/budget",
		"DELETE /api/v1/apps/{name}/budget",
		"POST /api/v1/apps/{name}/budget/override",
		"POST /api/v1/apps/{name}/budget/resume",
		"PUT /api/v1/costs/budgets/{id}",
		"DELETE /api/v1/costs/budgets/{id}",
		"PUT /api/v1/deploy-policies/{scope}/{id}",
		"DELETE /api/v1/deploy-policies/{scope}/{id}",
		"POST /api/v1/deploy-policies/signers",
		"DELETE /api/v1/deploy-policies/signers",
		"PATCH /api/v1/environments/{id}",
		"PUT /api/v1/apps/{name}/env/settings",
		"POST /api/v1/apps/{name}/secrets/{key}/lock",
		"PUT /api/v1/apps/{name}/protection",
		"POST /api/v1/apps/{name}/open-network",
		"DELETE /api/v1/apps/{name}/open-network",
		"DELETE /api/v1/apps/{name}/protection",
		"POST /api/v1/stacks/{name}/unlock",
		"PUT /api/v1/system/docker-guard",
		"PUT /api/v1/nodes/{id}/guardrails",
		"DELETE /api/v1/nodes/{id}/agent-update/hold",
		"POST /api/v1/nodes/{id}/agent-update/override",
		"POST /api/v1/cloud-accounts/{id}/aws/guard/kill-switch",
		"POST /api/v1/server-links/invitations",
		"POST /api/v1/server-links/accept",
		"POST /api/v1/server-links/{id}/confirm",
		"PUT /api/v1/server-links/{id}/grants",
		"POST /api/v1/server-links/{id}/resume",
		"PUT /api/v1/settings/ingress/edge",
		"POST /api/v1/settings/ingress/edge/trusted-proxies/apply-detected",
		"PUT /api/v1/settings/ingress/cloudflare",
		"POST /api/v1/security/emergency-unlock",
		"PUT /api/v1/security/policy",
		"PUT /api/v1/security/session-policies/{team_id}",
		"DELETE /api/v1/security/session-policies/{team_id}",
		"PUT /api/v1/security/session-policy/instance",
		"POST /api/v1/security/sessions/revoke-all",
	},
})

func refusedRoutes(byReason map[string][]string) map[string]string {
	out := map[string]string{}
	for reason, patterns := range byReason {
		for _, p := range patterns {
			out[p] = reason
		}
	}
	return out
}

var (
	agentResourcePath = regexp.MustCompile(`^/api/v[12]/(apps|databases)/([^/]+)(/|$)`)
	// Runtime keys that govern agents, nodes or this gate; agents may read but never write them.
	agentSafetySettingPrefixes = []string{
		"ai_control.",               // AI control mode and agent scopes
		"auth.",                     // sign-in, session and second factor policy
		"sessions.",                 // dashboard session limits and binding
		"agent.",                    // agent.fence_required feeds the node agent fence
		"nodes.",                    // node agent updates, patching and scale-in
		"policy.",                   // deploy policy knobs, including the trusted image signers
		"linking.",                  // whether other servers can link to this one, and how
		"networking.lan_open_",      // temporary network openings, including the one without a subnet limit
		"ingress.trusted_prox",      // who may name the visitor address, list and preset
		"ingress.geoip_database",    // source of the country rules
		"ingress.shield_bot_agents", // the bot list of every shielded domain
		"firewall.",                 // ports the host firewall keeps open
		"security.",                 // the advisory feed and the key that signs it
		"networking.export_allow_",  // private network opt-ins of outbound requests
		"networking.import_allow_",
		"networking.notify_allow_",
		"networking.lan_dns_allow_",
		"tracking.allow_private_networks",
		"providers.hostinger.api_base_url", // where the Hostinger account token is sent
		// Opt-ins that let backups and SSH host key scans reach private addresses.
		"backup.sftp_allow_private_networks",
		"backup.webdav_allow_private_networks",
		"backup.azure_allow_private_networks",
		"git.ssh_scan_allow_internal",
	}
)

const (
	runtimeSettingsPath = "/api/v1/settings/runtime/"
	// The one-click fix writes the same list as the edge routes agents are refused on.
	trustedProxiesFixPath = "/api/v1/fixes/" + trustedProxiesFixID + "/apply"
	// Writes the agent address, which agents are refused on in the mesh settings too.
	publicAddressFixPath = "/api/v1/fixes/mesh.public_address.set/apply"
)

// agentSafetySettingWrite reports a write to a safety runtime key, or an apply of pending changes.
func agentSafetySettingWrite(method, path string) bool {
	if method == http.MethodPost && (path == trustedProxiesFixPath || path == publicAddressFixPath) {
		return true
	}
	key, ok := strings.CutPrefix(path, runtimeSettingsPath)
	if !ok || key == "" {
		return false
	}
	if key == "apply" {
		return method == http.MethodPost
	}
	if method != http.MethodPut && method != http.MethodDelete {
		return false
	}
	return slices.ContainsFunc(agentSafetySettingPrefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}

// AIControlStore is the store surface the AI control gate and settings routes need.
type AIControlStore interface {
	GetAIControlSettings(ctx context.Context) (store.AIControlSettings, error)
	UpdateAIControlSettings(ctx context.Context, mode string, kinds []string, updatedBy string) error
	RevokeAgentTokens(ctx context.Context, internalName, internalAgent string) (int, error)
	CountAgentTokens(ctx context.Context, internalName, internalAgent string) (int, error)
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	EnvironmentOfApp(ctx context.Context, appName string) (*store.EnvironmentRef, error)
	EnvironmentOfDatabase(ctx context.Context, databaseName string) (*store.EnvironmentRef, error)
}

type aiControlCache struct {
	mu       sync.Mutex
	settings store.AIControlSettings
	loadedAt time.Time
	valid    bool
}

func (c *aiControlCache) get() (store.AIControlSettings, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.valid && time.Since(c.loadedAt) < aiControlCacheTTL {
		return c.settings, true
	}
	return store.AIControlSettings{}, false
}

func (c *aiControlCache) put(s store.AIControlSettings) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settings, c.loadedAt, c.valid = s, time.Now(), true
}

func (c *aiControlCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.valid = false
}

func (rt *Router) aiControlSettings(ctx context.Context) (store.AIControlSettings, error) {
	if s, ok := rt.aiControlCache.get(); ok {
		return s, nil
	}
	s, err := rt.aiControl.GetAIControlSettings(ctx)
	if err != nil {
		return store.AIControlSettings{}, err
	}
	rt.aiControlCache.put(s)
	return s, nil
}

// agentRequest is the part of a request the AI control decision depends on.
type agentRequest struct {
	Ability, Method, Path string
	Pattern               string
	ResourceKind          string
	ResourceName          string
	ProjectPathID         string
}

func newAgentRequest(r *http.Request, required string) agentRequest {
	req := agentRequest{Ability: required, Method: r.Method, Path: r.URL.Path, Pattern: r.Pattern}
	if strings.HasPrefix(routePath(r.Pattern), agentProjectRoutePrefix) {
		req.ProjectPathID = r.PathValue("id")
	}
	if m := agentResourcePath.FindStringSubmatch(r.URL.Path); m != nil {
		req.ResourceKind = strings.TrimSuffix(m[1], "s")
		req.ResourceName = r.PathValue("name")
		if req.ResourceName == "" {
			req.ResourceName = m[2]
		}
	}
	return req
}

// evaluateAgentAccess decides one agent class request. Admin mode without the ai-control flag behaves as operate.
func evaluateAgentAccess(s store.AIControlSettings, adminEnabled bool, req agentRequest, kindOf func(resourceKind, name string) (string, error)) (bool, string, error) {
	mode := s.Mode
	if mode == store.AIControlModeAdmin && !adminEnabled {
		mode = store.AIControlModeOperate
	}
	if mode != store.AIControlModeOperate && mode != store.AIControlModeAdmin {
		if mode == store.AIControlModeObserve {
			if req.Ability == AbilityRead {
				return true, "", nil
			}
			return false, msgAgentModeLimit, nil
		}
		return false, msgAgentDisabled, nil
	}
	if req.Method != http.MethodGet && strings.HasPrefix(req.Path, "/api/v1/settings/ai-control") {
		return false, msgAgentNoSelfAdmin, nil
	}
	if agentSafetySettingWrite(req.Method, req.Path) {
		return false, msgAgentNoSafety, nil
	}
	if reason, ok := agentRefusedRoutes[req.Pattern]; ok {
		return false, reason, nil
	}
	if mode == store.AIControlModeOperate && (req.Ability == AbilityRoot || req.Ability == AbilityWriteSensitive) {
		return false, msgAgentModeLimit, nil
	}
	if req.ResourceKind == "" {
		return true, "", nil
	}
	kind, err := kindOf(req.ResourceKind, req.ResourceName)
	if err != nil {
		return false, "", err
	}
	if !slices.Contains(s.AllowedEnvKinds, kind) {
		return false, msgAgentEnvLimit, nil
	}
	return true, "", nil
}

func (rt *Router) agentEnvironmentKind(ctx context.Context, resourceKind, name string) (string, error) {
	var ref *store.EnvironmentRef
	var err error
	if resourceKind == "database" {
		ref, err = rt.aiControl.EnvironmentOfDatabase(ctx, name)
	} else {
		ref, err = rt.aiControl.EnvironmentOfApp(ctx, name)
	}
	if err != nil {
		return "", err
	}
	if ref == nil || ref.Kind == "" {
		return aiControlKindCustom, nil
	}
	return ref.Kind, nil
}

// agentAccessRefusal returns why an agent request is refused by the AI control mode or the production gate, or "" when allowed.
func (rt *Router) agentAccessRefusal(ctx context.Context, rec *store.APIToken, req agentRequest) (string, error) {
	s, err := rt.aiControlSettings(ctx)
	if err != nil {
		return "", err
	}
	kindOf := func(k, n string) (string, error) { return rt.agentEnvironmentKind(ctx, k, n) }
	allowed, reason, err := evaluateAgentAccess(s, experimental.Enabled(experimental.AIControl), req, kindOf)
	if err != nil || !allowed {
		return reason, err
	}
	if reason, err := rt.agentScopeRefusal(ctx, req); reason != "" || err != nil {
		return reason, err
	}
	return rt.agentProductionRefusal(ctx, rec, req)
}

// aiControlRejects applies the AI control mode to an agent class request, writes the rejection and audits it, and reports whether the request was stopped.
func (rt *Router) aiControlRejects(w http.ResponseWriter, r *http.Request, rec *store.APIToken, required string) bool {
	if rec.AgentName == "" {
		return rt.confirmTokenHolds(w, r, rec, required)
	}
	if rt.aiControl == nil {
		return false
	}
	ctx := r.Context()
	reason, err := rt.agentAccessRefusal(ctx, rec, newAgentRequest(r, required))
	allowed := reason == ""
	if err != nil {
		rt.internalError(w, "api: ai control decision failed", err, slog.String("token_id", rec.ID))
		return true
	}
	status := http.StatusForbidden
	if allowed {
		verdict, berr := rt.agentBudgetRefusal(ctx, rec, newAgentRequest(r, required), r)
		if berr != nil {
			rt.internalError(w, "api: agent budget check failed", berr, slog.String("token_id", rec.ID))
			return true
		}
		if verdict.Held != nil {
			rt.recordAudit(withAgentName(ctx, rec.AgentName), r, required, "token", rec.ID, rec.Name, http.StatusAccepted)
			writeJSON(w, http.StatusAccepted, newHeldActionResponse(*verdict.Held))
			return true
		}
		if verdict.Reason == "" {
			return false
		}
		reason, status = verdict.Reason, http.StatusTooManyRequests
		if reason == msgAgentNoApprovals {
			status = http.StatusForbidden
		}
	}
	rt.recordAudit(withAgentName(ctx, rec.AgentName), r, required, "token", rec.ID, rec.Name, status)
	writeError(w, status, reason)
	return true
}

// confirmTokenHolds runs only the destructive hold for a token with confirm on and no agent name.
func (rt *Router) confirmTokenHolds(w http.ResponseWriter, r *http.Request, rec *store.APIToken, required string) bool {
	s := rt.tokenConfirmDB()
	if s == nil {
		return false
	}
	ctx := r.Context()
	confirm, err := s.GetAPITokenConfirm(ctx, rec.ID)
	if err != nil {
		rt.internalError(w, "api: token confirm lookup failed", err, slog.String("token_id", rec.ID))
		return true
	}
	if !confirm {
		return false
	}
	held, verdict, err := rt.agentDestructiveHold(ctx, rec, newAgentRequest(r, required), r)
	if err != nil {
		rt.internalError(w, "api: token confirm hold failed", err, slog.String("token_id", rec.ID))
		return true
	}
	switch {
	case !held:
		return false
	case verdict.Held != nil:
		rt.recordAudit(ctx, r, required, "token", rec.ID, rec.Name, http.StatusAccepted)
		writeJSON(w, http.StatusAccepted, newHeldActionResponse(*verdict.Held))
		return true
	case verdict.Reason != "":
		rt.recordAudit(ctx, r, required, "token", rec.ID, rec.Name, http.StatusForbidden)
		writeError(w, http.StatusForbidden, verdict.Reason)
		return true
	}
	return false
}

// aiControlRejectsPinned applies the gate to a session link minted from an agent token.
func (rt *Router) aiControlRejectsPinned(w http.ResponseWriter, r *http.Request, originTokenID, required string) bool {
	rec, err := rt.tokens.GetAPITokenByID(r.Context(), originTokenID)
	if err == nil {
		err = rt.bindAgent(r.Context(), rec)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return true
	}
	return rt.aiControlRejects(w, r, rec, required)
}
