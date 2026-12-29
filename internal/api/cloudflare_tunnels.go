package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareTunnelBodyLimit       = 1 << 16
	cloudflareTunnelHasConnectors   = "tunnel_has_connectors"
	cloudflareTunnelDNSConflict     = "dns_conflict"
	cloudflareTunnelRunReason       = "reveals the connector token of a Cloudflare tunnel"
	cloudflareTunnelDeleteReason    = "deletes a Cloudflare tunnel and the DNS records Levelrail made for it"
	cloudflareTunnelHostnamesReason = "removes a public hostname from a Cloudflare tunnel"
)

type cloudflareTunnelList struct {
	Tunnels []cloudflarehub.Tunnel `json:"tunnels"`
}

type cloudflareTunnelCreateRequest struct {
	Name   string `json:"name"`
	DryRun bool   `json:"dry_run"`
}

type cloudflareTunnelCreated struct {
	Tunnel cloudflarehub.Tunnel    `json:"tunnel"`
	Run    cloudflarehub.TunnelRun `json:"run"`
}

type cloudflareTunnelHostnamesRequest struct {
	Hostnames []cloudflarehub.HostnameRoute `json:"hostnames"`
	AutoCNAME *bool                         `json:"auto_cname"`
	DryRun    bool                          `json:"dry_run"`
}

type cloudflareTunnelHostnamesDryRun struct {
	Plan     cloudflarehub.Plan           `json:"plan"`
	Diff     []cloudflarehub.HostnameDiff `json:"diff"`
	Critical bool                         `json:"critical"`
	StepUp   *cloudflareDNSStepUp         `json:"step_up,omitempty"`
}

type cloudflareTunnelStatusBody struct {
	Status     string                          `json:"status"`
	Connectors []cloudflarehub.TunnelConnector `json:"connectors"`
	CheckedAt  string                          `json:"checked_at"`
}

// writeCloudflareTunnelError answers with the stable {error, message} body the dashboard branches on.
func writeCloudflareTunnelError(w http.ResponseWriter, status int, code, msg string) {
	// ref: 8e8dba39df32
	writeJSON(w, status, map[string]string{"error": code, "message": msg})
}

// cloudflareOwnership records tunnels Levelrail made; nil when the store cannot, so none count as managed.
func (rt *Router) cloudflareOwnership() cloudflarehub.Ownership {
	if db, ok := rt.cloudflareInventory.(*store.DB); ok {
		return store.HubOwnership{DB: db, Scope: cloudflareScope()}
	}
	return nil
}

func (rt *Router) cloudflareTunnelClient(w http.ResponseWriter, r *http.Request, dns bool) (*cloudflarehub.TunnelClient, bool) {
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureTunnels)
	if !ok {
		return nil, false
	}
	if dns {
		if _, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureDNS); !ok {
			return nil, false
		}
	}
	acct := rt.cloudflareAccountID(r.Context())
	if acct == "" {
		writeCloudflareTunnelError(w, http.StatusNotFound, "no_account", rt.cloudflareAccountHint(r.Context()))
		return nil, false
	}
	return &cloudflarehub.TunnelClient{C: c, AccountID: acct, Owned: rt.cloudflareOwnership()}, true
}

// cloudflareTunnelError maps a tunnel problem to a coded answer; no message carries a token.
func (rt *Router) cloudflareTunnelError(w http.ResponseWriter, msg string, err error) {
	var conflict *cloudflarehub.DNSConflictError
	var forbidden *cloudflarehub.ForbiddenError
	var apiErr *cloudflarehub.APIError
	switch {
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": cloudflareTunnelDNSConflict, "message": conflict.Error(), "hostname": conflict.Hostname, "record_id": conflict.RecordID})
	case errors.Is(err, cloudflarehub.ErrNotManaged):
		writeCloudflareTunnelError(w, http.StatusConflict, cloudflareDNSNotManaged, "this tunnel was not created by Levelrail, so it is read only here")
	case errors.Is(err, cloudflarehub.ErrTunnelConnectors):
		writeCloudflareTunnelError(w, http.StatusConflict, cloudflareTunnelHasConnectors, err.Error())
	case errors.Is(err, cloudflarehub.ErrInvalidTunnel):
		writeCloudflareTunnelError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.As(err, &forbidden):
		writeCloudflareTunnelError(w, http.StatusForbidden, "forbidden", forbidden.Error())
	case errors.Is(err, cloudflarehub.ErrNotFound):
		writeCloudflareTunnelError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, cloudflarehub.ErrRateLimited):
		writeCloudflareTunnelError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
	case errors.As(err, &apiErr) && rejectedInput(apiErr):
		writeCloudflareTunnelError(w, http.StatusBadRequest, "invalid_request", apiErr.Error())
	case errors.As(err, &apiErr):
		writeCloudflareTunnelError(w, http.StatusBadGateway, "upstream_error", apiErr.Error())
	default:
		rt.cloudflareConsoleError(w, msg, err)
	}
}

func (rt *Router) handleListCloudflareTunnels(w http.ResponseWriter, r *http.Request) {
	tc, ok := rt.cloudflareTunnelClient(w, r, false)
	if !ok {
		return
	}
	list, err := tc.List(r.Context())
	if err != nil {
		rt.cloudflareTunnelError(w, "api: list cloudflare tunnels", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareTunnelList{Tunnels: list})
}

func (rt *Router) handleCreateCloudflareTunnel(w http.ResponseWriter, r *http.Request) {
	tc, ok := rt.cloudflareTunnelClient(w, r, false)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareTunnelCreateRequest](w, r, cloudflareTunnelBodyLimit)
	if !ok {
		return
	}
	if err := cloudflarehub.ValidTunnelName(req.Name); err != nil {
		rt.cloudflareTunnelError(w, "api: create cloudflare tunnel", err)
		return
	}
	if wantsDryRun(r, req.DryRun) {
		p := cloudflarehub.BuildPlan("tunnel", "", "create", map[string]any{}, map[string]any{"name": req.Name})
		writeJSON(w, http.StatusOK, map[string]any{"plan": p})
		return
	}
	tun, err := tc.Create(r.Context(), req.Name)
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.create", tun.ID, req.Name, err)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: create cloudflare tunnel", err)
		return
	}
	run, err := tc.Run(r.Context(), tun.ID, tun.Name, true)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: cloudflare tunnel token", err)
		return
	}
	writeJSON(w, http.StatusCreated, cloudflareTunnelCreated{Tunnel: tun, Run: run})
}

func (rt *Router) handleGetCloudflareTunnelRun(w http.ResponseWriter, r *http.Request) {
	tc, ok := rt.cloudflareTunnelClient(w, r, false)
	if !ok {
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareTunnelRunReason) {
		return
	}
	tun, err := tc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.cloudflareTunnelError(w, "api: get cloudflare tunnel", err)
		return
	}
	run, err := tc.Run(r.Context(), tun.ID, tun.Name, false)
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.run", tun.ID, tun.Name, err)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: cloudflare tunnel token", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]cloudflarehub.TunnelRun{"run": run})
}

func (rt *Router) handleDeleteCloudflareTunnel(w http.ResponseWriter, r *http.Request) {
	tc, ok := rt.cloudflareTunnelClient(w, r, true)
	if !ok {
		return
	}
	force := r.URL.Query().Get("force") == "true"
	plan, err := tc.PlanDelete(r.Context(), r.PathValue("id"), force)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: plan cloudflare tunnel delete", err)
		return
	}
	if !rt.requireTunnelCNAMEZones(w, r, plan.CNAMEZones) {
		return
	}
	if wantsDryRun(r, false) {
		before := map[string]any{"name": plan.Tunnel.Name, "connectors": plan.Connectors, "cnames": cnameNames(plan.CNAMEs)}
		p := cloudflarehub.BuildPlan("tunnel", plan.Tunnel.ID, "delete", before, map[string]any{"deleted": true})
		p.Critical, p.Reason = true, cloudflareTunnelDeleteReason
		writeJSON(w, http.StatusOK, map[string]any{"plan": p, "critical": true, "cnames": plan.CNAMEs,
			"step_up": cloudflareDNSStepUp{Required: true, Reason: cloudflareTunnelDeleteReason}})
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareTunnelDeleteReason) {
		return
	}
	err = tc.Delete(r.Context(), plan, force)
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.delete", plan.Tunnel.ID, plan.Tunnel.Name, err)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: delete cloudflare tunnel", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": plan.Tunnel.ID, "deleted": true, "removed_cnames": cnameNames(plan.CNAMEs)})
}

func cnameNames(recs []cloudflarehub.DNSRecord) []string {
	out := make([]string, 0, len(recs))
	for _, r := range recs {
		out = append(out, r.Name)
	}
	return out
}

func (rt *Router) handlePutCloudflareTunnelHostnames(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[cloudflareTunnelHostnamesRequest](w, r, cloudflareTunnelBodyLimit)
	if !ok {
		return
	}
	auto := req.AutoCNAME == nil || *req.AutoCNAME
	tc, ok := rt.cloudflareTunnelClient(w, r, auto)
	if !ok {
		return
	}
	want, err := cloudflarehub.NormalizeRoutes(req.Hostnames)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: cloudflare tunnel hostnames", err)
		return
	}
	defer lockTunnelWrites()()
	plan, err := tc.PlanHostnames(r.Context(), r.PathValue("id"), want, auto)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: plan cloudflare tunnel hostnames", err)
		return
	}
	if !rt.requireTunnelCNAMEZones(w, r, plan.CNAMEZones()) {
		return
	}
	if wantsDryRun(r, req.DryRun) {
		cur := make([]string, 0, len(plan.Tunnel.Hostnames))
		for _, h := range plan.Tunnel.Hostnames {
			cur = append(cur, h.Hostname)
		}
		wanted := make([]string, 0, len(want))
		for _, h := range want {
			wanted = append(wanted, h.Hostname)
		}
		p := cloudflarehub.BuildPlan("tunnel", plan.Tunnel.ID, "hostnames", map[string]any{"hostnames": cur}, map[string]any{"hostnames": wanted, "cnames": plan.CNAMEChanges()})
		p.Critical = plan.Critical
		out := cloudflareTunnelHostnamesDryRun{Plan: p, Diff: plan.Diff, Critical: plan.Critical}
		if plan.Critical {
			p.Reason = cloudflareTunnelHostnamesReason
			out.Plan = p
			out.StepUp = &cloudflareDNSStepUp{Required: true, Reason: cloudflareTunnelHostnamesReason}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, plan.Critical, cloudflareTunnelHostnamesReason) {
		return
	}
	tun, err := tc.ApplyHostnames(r.Context(), plan)
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.hostnames", plan.Tunnel.ID, plan.Tunnel.Name, err)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: apply cloudflare tunnel hostnames", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]cloudflarehub.Tunnel{"tunnel": tun})
}

func (rt *Router) handleGetCloudflareTunnelStatus(w http.ResponseWriter, r *http.Request) {
	tc, ok := rt.cloudflareTunnelClient(w, r, false)
	if !ok {
		return
	}
	tun, err := tc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.cloudflareTunnelError(w, "api: get cloudflare tunnel status", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareTunnelStatusBody{Status: tun.Status, Connectors: tun.Connectors, CheckedAt: time.Now().UTC().Format(time.RFC3339)})
}

// auditCloudflareTunnel writes one audit row per tunnel write. The detail holds ids and names only, never a token.
func (rt *Router) auditCloudflareTunnel(r *http.Request, action, id, name string, writeErr error) {
	if rt.auditLog == nil {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: cloudflare tunnel audit id failed", slog.String("error", err.Error()))
		return
	}
	typ, actorID, actorName, _ := rt.currentActor(r)
	if typ == store.PrincipalTypeUser {
		typ = auditActorSession
	}
	status, result := http.StatusOK, "ok"
	if writeErr != nil {
		status, result = http.StatusBadGateway, "failed"
	}
	detail, _ := json.Marshal(map[string]string{"tunnel_id": id, "name": name, "result": result})
	entry := store.AuditEntry{
		ID: entryID, ActorType: typ, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot, Method: r.Method,
		Path: auditRequestPath(r.URL.Path), StatusCode: status, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: cloudflare tunnel audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}
