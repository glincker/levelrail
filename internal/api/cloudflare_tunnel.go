package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/store"
)

// CloudflareTunnelSecrets is the surface the Cloudflare Tunnel settings
// handlers need from internal/secrets.Manager: set the token (PUT),
// check whether one exists (GET's has_token, and PUT's "was a token
// already set" check for the omitted-token case), and clear it
// (DELETE). *secrets.Manager satisfies this structurally, the same
// "narrow, consumer-defined interface" shape GitHubAppSecrets already
// establishes.
type CloudflareTunnelSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// cloudflareTunnelResource is the wire shape for GET, PUT, and DELETE
// /api/v1/settings/cloudflare-tunnel. The token itself never appears
// here in either direction: PUT accepts one as a write-only request
// field (see updateCloudflareTunnelRequest), GET/PUT/DELETE responses
// only ever report HasToken.
type cloudflareTunnelResource struct {
	Enabled  bool `json:"enabled"`
	HasToken bool `json:"has_token"`
	// Status summarizes the cloudflared container's actual observed
	// state, derived fresh from reconcile_status
	// (cloudflaretunnel.ControllerName's own conditions) on every read,
	// the same "status lives in reconcile conditions, not a settings
	// column" convention handleDatabaseStatus already follows: "connected"
	// (cloudflared holds a connection to Cloudflare), "connecting" (inside the
	// start grace), "degraded" (connected, but a host firewall blocks the
	// connector), "error" (enabled but not converging) or "disconnected".
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// Network is the connector's own network.
	Network string `json:"network,omitempty"`
	// Subnet and Commands are set only while degraded; the commands are never run here.
	Subnet   string   `json:"subnet,omitempty"`
	Commands []string `json:"commands,omitempty"`
	// Services are the URLs to use for public hostnames on this install.
	Services tunnelServices `json:"services"`
	// Problem is "firewall" or "origin" while degraded.
	Problem string `json:"problem,omitempty"`
	// DSM means firewall rules are set in the Synology control panel, so no commands are given.
	DSM bool `json:"dsm,omitempty"`
}

func (rt *Router) toCloudflareTunnelResource(ctx context.Context, s store.CloudflareTunnelSettings) cloudflareTunnelResource {
	res := cloudflareTunnelResource{Enabled: s.Enabled, Network: cloudflaretunnel.NetworkName(rt.brand.ShortName),
		Services: rt.tunnelServiceURLs(), DSM: hostIsSynology()}

	if rt.cloudflareTunnelSecrets != nil {
		exists, err := rt.cloudflareTunnelSecrets.Exists(ctx, store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey)
		if err != nil {
			rt.logger.Warn("api: check cloudflare tunnel token failed", slog.String("error", err.Error()))
		}
		res.HasToken = exists
	}

	// A pass already in flight can still record Ready after the switch is off.
	if !s.Enabled {
		res.Status = "disconnected"
		return res
	}

	conditions, err := rt.deploys.GetConditions(ctx, cloudflaretunnel.ControllerName)
	if err != nil {
		rt.logger.Warn("api: get cloudflare tunnel conditions failed", slog.String("error", err.Error()))
		res.Status = "disconnected"
		return res
	}
	res.Status, res.Message = cloudflareTunnelStatus(conditions)
	if res.Status == tunnelStatusDegraded {
		res.Message, res.Subnet, res.Commands = splitFirewallNotice(res.Message)
		res.Problem = tunnelProblem(conditions)
		if res.DSM && res.Problem == tunnelProblemFirewall {
			res.Message, res.Commands = dsmFirewallNotice, nil
		}
	}
	return res
}

const tunnelStatusDegraded = "degraded"

const (
	tunnelProblemFirewall = "firewall"
	tunnelProblemOrigin   = "origin"
)

func tunnelProblem(conditions []reconcile.Condition) string {
	for _, c := range conditions {
		if c.Type == reconcile.ConditionTypeReady && c.Reason == cloudflaretunnel.ReasonOriginUnreachable {
			return tunnelProblemOrigin
		}
	}
	return tunnelProblemFirewall
}

// splitFirewallNotice separates the blocked origin message into text, subnet and commands.
func splitFirewallNotice(notice string) (message, subnet string, commands []string) {
	lines := strings.Split(notice, "\n")
	for _, line := range lines[1:] {
		rest, ok := strings.CutPrefix(line, cloudflaretunnel.FirewallCommandPrefix)
		if !ok {
			continue
		}
		subnet, _, _ = strings.Cut(rest, " ")
		commands = append(commands, line)
	}
	return lines[0], subnet, commands
}

// cloudflareTunnelStatus reduces the controller's own Ready condition to
// the states an operator cares about: "connected" (True), "degraded" or "error" (False),
// "connecting" or "disconnected" (no conditions yet, or disabled).
func cloudflareTunnelStatus(conditions []reconcile.Condition) (status, message string) {
	for _, c := range conditions {
		if c.Type != reconcile.ConditionTypeReady {
			continue
		}
		switch c.Status {
		case reconcile.ConditionTrue:
			return "connected", c.Message
		case reconcile.ConditionFalse:
			if c.Reason == cloudflaretunnel.ReasonOriginBlocked || c.Reason == cloudflaretunnel.ReasonOriginUnreachable {
				return tunnelStatusDegraded, c.Message
			}
			return "error", c.Message
		default:
			if c.Reason == cloudflaretunnel.ReasonConnecting {
				return "connecting", c.Message
			}
			return "disconnected", ""
		}
	}
	return "disconnected", ""
}

// handleGetCloudflareTunnelSettings handles GET
// /api/v1/settings/cloudflare-tunnel. AbilityRead, matching GET
// /api/v1/settings/email and GET /api/v1/settings/ingress.
func (rt *Router) handleGetCloudflareTunnelSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get cloudflare tunnel settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.toCloudflareTunnelResource(r.Context(), settings))
}

type updateCloudflareTunnelRequest struct {
	// Enabled is optional: omitted keeps the stored setting.
	Enabled *bool `json:"enabled,omitempty"`
	// Token is optional on update: empty means "leave the currently
	// stored token unchanged", the same convention
	// updateOAuthProviderSettingsRequest.ClientSecret already establishes.
	Token string `json:"token,omitempty"`
}

// handleUpdateCloudflareTunnelSettings handles PUT
// /api/v1/settings/cloudflare-tunnel. AbilityRoot: instance-level
// infrastructure config, the same tier PUT /api/v1/settings/oauth/{provider}
// and PUT /api/v1/settings/ingress use. Returns 501 without
// cloudflareTunnelSecrets configured (no master key).
func (rt *Router) handleUpdateCloudflareTunnelSettings(w http.ResponseWriter, r *http.Request) {
	if rt.cloudflareTunnelSecrets == nil {
		writeError(w, http.StatusNotImplemented, "cloudflare tunnel is not configured on this control plane (no master key set)")
		return
	}

	var req updateCloudflareTunnelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Token = strings.TrimSpace(req.Token)
	if req.Token != "" && !validTunnelToken(req.Token) {
		writeError(w, http.StatusBadRequest, "token is not a Cloudflare tunnel token: paste only the token value from the Zero Trust dashboard, not the whole install command")
		return
	}

	settings, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get cloudflare tunnel settings failed", err)
		return
	}
	wasEnabled := settings.Enabled
	if req.Enabled != nil {
		settings.Enabled = *req.Enabled
	}

	key := store.CloudflareTunnelSecretsKey()
	hasToken := req.Token != ""
	if !hasToken {
		exists, err := rt.cloudflareTunnelSecrets.Exists(r.Context(), key, store.CloudflareTunnelTokenEnvKey)
		if err != nil {
			rt.internalError(w, "api: check cloudflare tunnel token failed", err)
			return
		}
		hasToken = exists
	}
	if settings.Enabled && !hasToken {
		writeError(w, http.StatusBadRequest, "token is required the first time cloudflare tunnel is enabled")
		return
	}

	if req.Token != "" {
		if err := rt.cloudflareTunnelSecrets.SetValue(r.Context(), key, store.CloudflareTunnelTokenEnvKey, req.Token); err != nil {
			rt.internalError(w, "api: save cloudflare tunnel token failed", err)
			return
		}
	}

	if err := rt.cloudflareTunnel.UpdateCloudflareTunnelSettings(r.Context(), settings); err != nil {
		rt.internalError(w, "api: update cloudflare tunnel settings failed", err)
		return
	}
	if req.Token != "" || req.Enabled != nil && *req.Enabled != wasEnabled {
		rt.tunnelConfigChanged(r.Context(), settings.Enabled)
	}
	writeJSON(w, http.StatusOK, rt.toCloudflareTunnelResource(r.Context(), settings))
}

// tunnelConfigChanged replaces the last pass's verdict at once, so a changed
// token or switch never keeps reading "connected", and asks for a pass now.
func (rt *Router) tunnelConfigChanged(ctx context.Context, enabled bool) {
	if st, ok := rt.deploys.(reconcile.Store); ok {
		cond := reconcile.Condition{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: "Disabled"}
		if enabled {
			cond.Reason, cond.Message = cloudflaretunnel.ReasonConnecting, "applying the new tunnel settings"
		}
		if err := st.UpsertConditions(ctx, cloudflaretunnel.ControllerName, []reconcile.Condition{cond}); err != nil {
			rt.logger.Warn("api: reset cloudflare tunnel status failed", slog.String("error", err.Error()))
		}
	}
	// Without this the engine skips rewriting a verdict it believes is already stored.
	if f, ok := rt.reconcileNudger.(interface{ ForgetStatus(string) }); ok {
		f.ForgetStatus(cloudflaretunnel.ControllerName)
	}
	rt.nudgeReconciler()
}

// validTunnelToken mirrors cloudflared's own decoding: base64 JSON with account, secret and tunnel ID.
func validTunnelToken(token string) bool {
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return false
	}
	var t struct {
		Account string `json:"a"`
		Secret  string `json:"s"`
		Tunnel  string `json:"t"`
	}
	return json.Unmarshal(raw, &t) == nil && t.Account != "" && t.Secret != "" && t.Tunnel != ""
}

// handleDisconnectCloudflareTunnel handles DELETE
// /api/v1/settings/cloudflare-tunnel: disables the tunnel and clears the
// stored token, matching DELETE /api/v1/github-app's own AbilityRoot
// tier for a comparable "disconnect an integration" action. Idempotent:
// disconnecting an already-disconnected tunnel is not an error.
func (rt *Router) handleDisconnectCloudflareTunnel(w http.ResponseWriter, r *http.Request) {
	if rt.cloudflareTunnelSecrets == nil {
		writeError(w, http.StatusNotImplemented, "cloudflare tunnel is not configured on this control plane (no master key set)")
		return
	}

	if err := rt.cloudflareTunnelSecrets.DeleteAll(r.Context(), store.CloudflareTunnelSecretsKey()); err != nil {
		rt.internalError(w, "api: clear cloudflare tunnel token failed", err)
		return
	}
	settings := store.CloudflareTunnelSettings{Enabled: false}
	if err := rt.cloudflareTunnel.UpdateCloudflareTunnelSettings(r.Context(), settings); err != nil {
		rt.internalError(w, "api: disconnect cloudflare tunnel failed", err)
		return
	}
	rt.tunnelConfigChanged(r.Context(), false)
	writeJSON(w, http.StatusOK, rt.toCloudflareTunnelResource(r.Context(), settings))
}
