package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/hetznerhub"
	"github.com/glincker/levelrail/internal/store"
)

const (
	hetznerWriteBodyLimit = 1 << 16

	hetznerShutdownReason = "shuts a server down"
	hetznerDeleteReason   = "permanently deletes a server"
	hetznerRulesReason    = "removes firewall rules"

	auditHetznerServerPrefix = "hetzner.server."
	auditHetznerLabels       = "hetzner.server.labels"
	auditHetznerDelete       = "hetzner.server.delete"
	auditHetznerRules        = "hetzner.firewall.rules_set"
)

// hetznerResource names the Hetzner object a write targets.
type hetznerResource struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// hetznerPlan is the dry run answer: current state read from Hetzner, the change, and the step-up rule.
type hetznerPlan struct {
	DryRun   bool                `json:"dry_run"`
	Resource hetznerResource     `json:"resource"`
	Current  any                 `json:"current"`
	Change   any                 `json:"change"`
	Critical bool                `json:"critical"`
	StepUp   cloudflareDNSStepUp `json:"step_up"`
}

// hetznerWriteResult is the answer of a real write; poll each action on GET /api/v1/hetzner/actions/{id}.
type hetznerWriteResult struct {
	DryRun   bool                `json:"dry_run"`
	Resource hetznerResource     `json:"resource"`
	Action   *hetznerhub.Action  `json:"action,omitempty"`
	Actions  []hetznerhub.Action `json:"actions"`
	Labels   map[string]string   `json:"labels,omitempty"`
}

func newHetznerPlan(res hetznerResource, current, change any, critical bool, reason string) hetznerPlan {
	// ref: b928105c498b
	p := hetznerPlan{DryRun: true, Resource: res, Current: current, Change: change, Critical: critical}
	p.StepUp = cloudflareDNSStepUp{Required: critical}
	if critical {
		p.StepUp.Reason = reason
	}
	return p
}

// hetznerWriteError maps a failed write; a 4xx from Hetzner is the operator's request, never a server fault.
func (rt *Router) hetznerWriteError(w http.ResponseWriter, msg string, err error) {
	var apiErr *hetznerhub.APIError
	switch {
	case errors.Is(err, hetznerhub.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, hetznerhub.ErrForbidden):
		writeError(w, http.StatusBadGateway, "the stored hetzner token cannot write, create a token with Read and Write permission")
	case errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound:
		writeError(w, http.StatusNotFound, "hetzner has no such object in this project")
	case errors.As(err, &apiErr) && slices.Contains([]int{http.StatusConflict, http.StatusUnprocessableEntity, http.StatusLocked}, apiErr.Status):
		writeError(w, http.StatusConflict, apiErr.Message)
	case errors.As(err, &apiErr):
		writeError(w, http.StatusBadGateway, apiErr.Message)
	default:
		rt.hetznerHubError(w, msg, err)
	}
}

func hubInvHetzner(_ *http.Request, l *hubLayer) { l.invalidateKinds(hetznerCacheKind) }

// auditHetznerWrite writes one row per real write; dry runs never reach it and no token is in the detail.
func (rt *Router) auditHetznerWrite(r *http.Request, action string, res hetznerResource, writeErr error) {
	if rt.auditLog == nil {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: hetzner audit id failed", slog.String("error", err.Error()))
		return
	}
	typ, actorID, name, _ := rt.currentActor(r)
	if typ == store.PrincipalTypeUser {
		typ = auditActorSession
	}
	status, result := http.StatusOK, "ok"
	if writeErr != nil {
		status, result = http.StatusBadGateway, "failed"
	}
	detail, _ := json.Marshal(map[string]string{"resource_kind": res.Kind, "resource_id": res.ID, "resource_name": res.Name, "result": result})
	entry := store.AuditEntry{
		ID: id, ActorType: typ, ActorID: actorID, ActorName: name, Ability: AbilityRoot, Method: r.Method,
		Path: auditRequestPath(r.URL.Path), StatusCode: status, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: hetzner audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}

// hetznerServerFor reads the server live and answers the error itself when it cannot.
func (rt *Router) hetznerServerFor(w http.ResponseWriter, r *http.Request, hub HetznerHubService) (hetznerhub.Item, bool) {
	srv, err := hub.GetServer(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.hetznerWriteError(w, "api: hetzner get server", err)
		return hetznerhub.Item{}, false
	}
	return srv, true
}

func serverResource(srv hetznerhub.Item) hetznerResource {
	return hetznerResource{Kind: hetznerhub.KindServers, ID: srv.ID, Name: srv.Name}
}

type hetznerDryBody struct {
	DryRun bool `json:"dry_run"`
}

func (rt *Router) handleHetznerServerAction(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	verb := r.PathValue("action")
	if !hetznerhub.ValidServerAction(verb) {
		writeError(w, http.StatusBadRequest, "action must be poweron, shutdown or reboot")
		return
	}
	var body hetznerDryBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON")
		return
	}
	srv, ok := rt.hetznerServerFor(w, r, hub)
	if !ok {
		return
	}
	res := serverResource(srv)
	critical := verb == hetznerhub.ActionShutdown
	if wantsDryRun(r, body.DryRun) {
		writeJSON(w, http.StatusOK, newHetznerPlan(res, srv, map[string]string{"action": verb}, critical, hetznerShutdownReason))
		return
	}
	if !rt.requireHubStepUp(w, r, hetznerHubID, critical, hetznerShutdownReason) {
		return
	}
	act, err := hub.ServerAction(r.Context(), res.ID, verb)
	rt.auditHetznerWrite(r, auditHetznerServerPrefix+verb, res, err)
	if err != nil {
		rt.hetznerWriteError(w, "api: hetzner server action", err)
		return
	}
	writeJSON(w, http.StatusOK, hetznerWriteResult{Resource: res, Action: &act, Actions: []hetznerhub.Action{act}})
}

func (rt *Router) handleHetznerServerLabels(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[struct {
		Labels map[string]string `json:"labels"`
		DryRun bool              `json:"dry_run"`
	}](w, r, hetznerWriteBodyLimit)
	if !ok {
		return
	}
	if req.Labels == nil {
		writeError(w, http.StatusBadRequest, "labels is required (an object, {} clears every label)")
		return
	}
	srv, ok := rt.hetznerServerFor(w, r, hub)
	if !ok {
		return
	}
	res := serverResource(srv)
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, newHetznerPlan(res, srv, map[string]any{"labels": req.Labels}, false, ""))
		return
	}
	labels, err := hub.SetServerLabels(r.Context(), res.ID, req.Labels)
	rt.auditHetznerWrite(r, auditHetznerLabels, res, err)
	if err != nil {
		rt.hetznerWriteError(w, "api: hetzner server labels", err)
		return
	}
	writeJSON(w, http.StatusOK, hetznerWriteResult{Resource: res, Actions: []hetznerhub.Action{}, Labels: labels})
}

func (rt *Router) handleHetznerFirewallRules(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[struct {
		Rules  *[]hetznerhub.FirewallRule `json:"rules"`
		DryRun bool                       `json:"dry_run"`
	}](w, r, hetznerWriteBodyLimit)
	if !ok {
		return
	}
	if req.Rules == nil {
		writeError(w, http.StatusBadRequest, "rules is required (an array, [] removes every rule)")
		return
	}
	rules := hetznerhub.NormalizeRules(*req.Rules)
	if err := hetznerhub.ValidateRules(rules); err != nil {
		rt.hetznerWriteError(w, "api: hetzner firewall rules", err)
		return
	}
	fw, err := hub.GetFirewall(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.hetznerWriteError(w, "api: hetzner get firewall", err)
		return
	}
	res := hetznerResource{Kind: hetznerhub.KindFirewalls, ID: fw.ID, Name: fw.Name}
	removed := hetznerhub.RulesRemoved(fw.Rules, rules)
	critical := removed > 0
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, newHetznerPlan(res, fw, map[string]any{"rules": rules, "removed": removed}, critical, hetznerRulesReason))
		return
	}
	if !rt.requireHubStepUp(w, r, hetznerHubID, critical, hetznerRulesReason) {
		return
	}
	acts, err := hub.SetFirewallRules(r.Context(), fw.ID, rules)
	rt.auditHetznerWrite(r, auditHetznerRules, res, err)
	if err != nil {
		rt.hetznerWriteError(w, "api: hetzner firewall rules", err)
		return
	}
	out := hetznerWriteResult{Resource: res, Actions: acts}
	if len(acts) > 0 {
		out.Action = &acts[0]
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleHetznerServerDelete(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	var body struct {
		Confirm string `json:"confirm"`
		DryRun  bool   `json:"dry_run"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON")
		return
	}
	if body.Confirm == "" {
		body.Confirm = r.URL.Query().Get("confirm")
	}
	srv, ok := rt.hetznerServerFor(w, r, hub)
	if !ok {
		return
	}
	res := serverResource(srv)
	if wantsDryRun(r, body.DryRun) {
		writeJSON(w, http.StatusOK, newHetznerPlan(res, srv, map[string]any{"delete": true, "confirm": srv.Name}, true, hetznerDeleteReason))
		return
	}
	if body.Confirm != srv.Name {
		writeError(w, http.StatusBadRequest, "confirm must equal the server name")
		return
	}
	if !rt.requireHubStepUp(w, r, hetznerHubID, true, hetznerDeleteReason) {
		return
	}
	act, err := hub.DeleteServer(r.Context(), res.ID)
	rt.auditHetznerWrite(r, auditHetznerDelete, res, err)
	if err != nil {
		rt.hetznerWriteError(w, "api: hetzner delete server", err)
		return
	}
	writeJSON(w, http.StatusOK, hetznerWriteResult{Resource: res, Action: &act, Actions: []hetznerhub.Action{act}})
}

func (rt *Router) handleGetHetznerAction(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	act, err := hub.GetAction(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.hetznerWriteError(w, "api: hetzner get action", err)
		return
	}
	writeJSON(w, http.StatusOK, act)
}
