package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/store"
)

const (
	digitalOceanWriteBodyLimit = 1 << 16

	digitalOceanPowerOffReason = "cuts droplet power without shutting it down"
	digitalOceanTagsReason     = "removes a tag a firewall uses to protect this droplet"
	digitalOceanRulesReason    = "removes firewall rules"
	digitalOceanRecordReason   = "deletes a DNS record"
	digitalOceanRepointReason  = "changes where a DNS record points"

	auditDigitalOceanDropletPrefix = "digitalocean.droplet."
	auditDigitalOceanSnapshot      = "digitalocean.droplet.snapshot"
	auditDigitalOceanTags          = "digitalocean.droplet.tags"
	auditDigitalOceanRules         = "digitalocean.firewall.rules_set"
	auditDigitalOceanRecordPrefix  = "digitalocean.domain_record."
)

// digitalOceanResource names the DigitalOcean object a write targets.
type digitalOceanResource struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Domain string `json:"domain,omitempty"`
}

// digitalOceanPlan is the dry run answer: current state read from DigitalOcean, the change, and the step-up rule.
type digitalOceanPlan struct {
	DryRun   bool                 `json:"dry_run"`
	Resource digitalOceanResource `json:"resource"`
	Current  any                  `json:"current"`
	Change   any                  `json:"change"`
	Critical bool                 `json:"critical"`
	StepUp   cloudflareDNSStepUp  `json:"step_up"`
}

// digitalOceanWriteResult is the answer of a real write; poll each action on GET /api/v1/digitalocean/actions/{id}.
type digitalOceanWriteResult struct {
	DryRun   bool                 `json:"dry_run"`
	Resource digitalOceanResource `json:"resource"`
	Action   *dohub.Action        `json:"action,omitempty"`
	Actions  []dohub.Action       `json:"actions"`
	Tags     []string             `json:"tags,omitempty"`
	Firewall *dohub.Firewall      `json:"firewall,omitempty"`
	Record   *dohub.Record        `json:"record,omitempty"`
}

type digitalOceanRuleChange struct {
	Direction string             `json:"direction"`
	Rule      dohub.FirewallRule `json:"rule"`
}

func newDigitalOceanPlan(res digitalOceanResource, current, change any, critical bool, reason string) digitalOceanPlan {
	// ref: f2391de69a83
	p := digitalOceanPlan{DryRun: true, Resource: res, Current: current, Change: change, Critical: critical}
	p.StepUp = cloudflareDNSStepUp{Required: critical}
	if critical {
		p.StepUp.Reason = reason
	}
	return p
}

// digitalOceanWriteError maps a failed write; a 4xx from DigitalOcean is the operator's request, never a server fault.
func (rt *Router) digitalOceanWriteError(w http.ResponseWriter, msg string, err error) {
	var apiErr *dohub.APIError
	switch {
	case errors.Is(err, dohub.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, dohub.ErrForbidden):
		writeError(w, http.StatusBadGateway, "the stored digitalocean token cannot write, create a token with the write scope")
	case errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound:
		writeError(w, http.StatusNotFound, "digitalocean has no such object in this account")
	case errors.As(err, &apiErr) && slices.Contains([]int{http.StatusConflict, http.StatusUnprocessableEntity, http.StatusLocked}, apiErr.Status):
		writeError(w, http.StatusConflict, apiErr.Message)
	case errors.As(err, &apiErr):
		writeError(w, http.StatusBadGateway, apiErr.Message)
	default:
		rt.digitalOceanHubError(w, msg, err)
	}
}

func hubInvDigitalOcean(_ *http.Request, l *hubLayer) { l.invalidateKinds(digitalOceanCacheKind) }

// auditDigitalOceanWrite writes one row per real write; dry runs never reach it and no token is in the detail.
func (rt *Router) auditDigitalOceanWrite(r *http.Request, action string, res digitalOceanResource, writeErr error) {
	if rt.auditLog == nil {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: digitalocean audit id failed", slog.String("error", err.Error()))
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
	detail, _ := json.Marshal(map[string]string{"resource_kind": res.Kind, "resource_id": res.ID, "resource_name": res.Name, "resource_domain": res.Domain, "result": result})
	entry := store.AuditEntry{
		ID: id, ActorType: typ, ActorID: actorID, ActorName: name, Ability: AbilityRoot, Method: r.Method,
		Path: auditRequestPath(r.URL.Path), StatusCode: status, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: digitalocean audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}

// digitalOceanDropletFor reads the droplet live and answers the error itself when it cannot.
func (rt *Router) digitalOceanDropletFor(w http.ResponseWriter, r *http.Request, hub DigitalOceanHubService) (dohub.Item, digitalOceanResource, bool) {
	d, err := hub.GetDroplet(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean get droplet", err)
		return dohub.Item{}, digitalOceanResource{}, false
	}
	return d, digitalOceanResource{Kind: dohub.KindDroplets, ID: d.ID, Name: d.Name}, true
}

func (rt *Router) handleDigitalOceanDropletAction(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	verb := r.PathValue("action")
	if !dohub.ValidDropletAction(verb) {
		writeError(w, http.StatusBadRequest, "action must be power_on, power_cycle, reboot, shutdown or power_off")
		return
	}
	var body struct {
		DryRun bool `json:"dry_run"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON")
		return
	}
	d, res, ok := rt.digitalOceanDropletFor(w, r, hub)
	if !ok {
		return
	}
	critical := verb == dohub.ActionPowerOff || verb == dohub.ActionPowerCycle
	if wantsDryRun(r, body.DryRun) {
		writeJSON(w, http.StatusOK, newDigitalOceanPlan(res, d, map[string]string{"action": verb}, critical, digitalOceanPowerOffReason))
		return
	}
	if !rt.requireHubStepUp(w, r, digitalOceanHubID, critical, digitalOceanPowerOffReason) {
		return
	}
	act, err := hub.DropletAction(r.Context(), res.ID, verb)
	rt.auditDigitalOceanWrite(r, auditDigitalOceanDropletPrefix+verb, res, err)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean droplet action", err)
		return
	}
	writeJSON(w, http.StatusOK, digitalOceanWriteResult{Resource: res, Action: &act, Actions: []dohub.Action{act}})
}

func (rt *Router) handleDigitalOceanDropletSnapshot(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[struct {
		Name   string `json:"name"`
		DryRun bool   `json:"dry_run"`
	}](w, r, digitalOceanWriteBodyLimit)
	if !ok {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	d, res, ok := rt.digitalOceanDropletFor(w, r, hub)
	if !ok {
		return
	}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, newDigitalOceanPlan(res, d, map[string]string{"action": "snapshot", "name": req.Name}, false, ""))
		return
	}
	act, err := hub.SnapshotDroplet(r.Context(), res.ID, req.Name)
	rt.auditDigitalOceanWrite(r, auditDigitalOceanSnapshot, res, err)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean snapshot", err)
		return
	}
	writeJSON(w, http.StatusOK, digitalOceanWriteResult{Resource: res, Action: &act, Actions: []dohub.Action{act}})
}

func (rt *Router) handleDigitalOceanDropletTags(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[struct {
		Tags   *[]string `json:"tags"`
		DryRun bool      `json:"dry_run"`
	}](w, r, digitalOceanWriteBodyLimit)
	if !ok {
		return
	}
	if req.Tags == nil {
		writeError(w, http.StatusBadRequest, "tags is required (an array, [] removes every tag)")
		return
	}
	want, err := dohub.NormalizeTags(*req.Tags)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean tags", err)
		return
	}
	d, res, ok := rt.digitalOceanDropletFor(w, r, hub)
	if !ok {
		return
	}
	add, remove := dohub.DiffTags(d.Tags, want)
	critical, err := digitalOceanTagsGuardFirewall(r.Context(), hub, remove)
	if errors.Is(err, dohub.ErrForbidden) {
		writeError(w, http.StatusBadGateway, "the stored digitalocean token cannot read firewalls, which a tag removal checks first")
		return
	}
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean tags", err)
		return
	}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, newDigitalOceanPlan(res, d, map[string]any{"tags": want, "add": add, "remove": remove}, critical, digitalOceanTagsReason))
		return
	}
	if !rt.requireHubStepUp(w, r, digitalOceanHubID, critical, digitalOceanTagsReason) {
		return
	}
	err = hub.ApplyDropletTags(r.Context(), res.ID, add, remove)
	rt.auditDigitalOceanWrite(r, auditDigitalOceanTags, res, err)
	if err != nil {
		// Tags apply one call at a time, so answer with what the droplet holds now after a partial failure.
		if !errors.Is(err, dohub.ErrPartialTags) {
			rt.digitalOceanWriteError(w, "api: digitalocean tags", err)
			return
		}
		if now, gerr := hub.GetDroplet(r.Context(), res.ID); gerr == nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "the tag change stopped partway, tags shows what the droplet holds now", "tags": now.Tags})
			return
		}
		rt.digitalOceanWriteError(w, "api: digitalocean tags", err)
		return
	}
	writeJSON(w, http.StatusOK, digitalOceanWriteResult{Resource: res, Actions: []dohub.Action{}, Tags: want})
}

func (rt *Router) handleDigitalOceanFirewallRules(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[struct {
		Inbound  *[]dohub.FirewallRule `json:"inbound_rules"`
		Outbound *[]dohub.FirewallRule `json:"outbound_rules"`
		DryRun   bool                  `json:"dry_run"`
	}](w, r, digitalOceanWriteBodyLimit)
	if !ok {
		return
	}
	if req.Inbound == nil && req.Outbound == nil {
		writeError(w, http.StatusBadRequest, "inbound_rules or outbound_rules is required (an array, [] removes every rule of that direction, an absent one stays as it is)")
		return
	}
	fw, err := hub.GetFirewall(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean get firewall", err)
		return
	}
	in, out := fw.InboundRules, fw.OutboundRules
	if req.Inbound != nil {
		in = *req.Inbound
	}
	if req.Outbound != nil {
		out = *req.Outbound
	}
	if err := errors.Join(dohub.ValidateRules(in, true), dohub.ValidateRules(out, false)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	added, removed := []digitalOceanRuleChange{}, []digitalOceanRuleChange{}
	for _, d := range []struct {
		name      string
		cur, next []dohub.FirewallRule
	}{{"inbound", fw.InboundRules, in}, {"outbound", fw.OutboundRules, out}} {
		a, rm := dohub.DiffRules(d.cur, d.next)
		for _, rule := range a {
			added = append(added, digitalOceanRuleChange{Direction: d.name, Rule: rule})
		}
		for _, rule := range rm {
			removed = append(removed, digitalOceanRuleChange{Direction: d.name, Rule: rule})
		}
	}
	res := digitalOceanResource{Kind: dohub.KindFirewalls, ID: fw.ID, Name: fw.Name}
	critical := len(removed) > 0
	if wantsDryRun(r, req.DryRun) {
		change := map[string]any{"inbound_rules": in, "outbound_rules": out, "added": added, "removed": removed}
		writeJSON(w, http.StatusOK, newDigitalOceanPlan(res, fw, change, critical, digitalOceanRulesReason))
		return
	}
	if !rt.requireHubStepUp(w, r, digitalOceanHubID, critical, digitalOceanRulesReason) {
		return
	}
	updated, err := hub.SetFirewallRules(r.Context(), fw, in, out)
	rt.auditDigitalOceanWrite(r, auditDigitalOceanRules, res, err)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean firewall rules", err)
		return
	}
	writeJSON(w, http.StatusOK, digitalOceanWriteResult{Resource: res, Actions: []dohub.Action{}, Firewall: &updated})
}

// digitalOceanRecordBody is a record plus the dry run flag; the record fields sit at the top level.
type digitalOceanRecordBody struct {
	dohub.Record
	DryRun bool `json:"dry_run"`
}

func digitalOceanRecordResource(domain string, rec dohub.Record) digitalOceanResource {
	return digitalOceanResource{Kind: dohub.KindDomainRecords, ID: rec.ID, Name: rec.Name, Domain: domain}
}

func (rt *Router) handleDigitalOceanRecordCreate(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[digitalOceanRecordBody](w, r, digitalOceanWriteBodyLimit)
	if !ok {
		return
	}
	domain := r.PathValue("domain")
	if !dohub.ValidDomain(domain) {
		writeError(w, http.StatusBadRequest, "domain is not valid")
		return
	}
	if err := dohub.ValidateRecord(req.Record); err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean record", err)
		return
	}
	res := digitalOceanRecordResource(domain, dohub.Record{Name: req.Name})
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, newDigitalOceanPlan(res, nil, map[string]any{"record": req.Record}, false, ""))
		return
	}
	rec, err := hub.CreateRecord(r.Context(), domain, req.Record)
	res.ID = rec.ID
	rt.auditDigitalOceanWrite(r, auditDigitalOceanRecordPrefix+"create", res, err)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean create record", err)
		return
	}
	writeJSON(w, http.StatusOK, digitalOceanWriteResult{Resource: res, Actions: []dohub.Action{}, Record: &rec})
}

func (rt *Router) handleDigitalOceanRecordUpdate(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[digitalOceanRecordBody](w, r, digitalOceanWriteBodyLimit)
	if !ok {
		return
	}
	domain, id := r.PathValue("domain"), r.PathValue("id")
	cur, err := hub.GetRecord(r.Context(), domain, id)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean get record", err)
		return
	}
	next := dohub.MergeRecord(req.Record, cur)
	if err := dohub.ValidateRecord(next); err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean record", err)
		return
	}
	res := digitalOceanRecordResource(domain, cur)
	// Repointing a live record can take over its traffic or mail, so it needs the same step-up as a delete.
	critical := !strings.EqualFold(next.Type, cur.Type) || !strings.EqualFold(next.Name, cur.Name) || next.Data != cur.Data
	reason := ""
	if critical {
		reason = digitalOceanRepointReason
	}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, newDigitalOceanPlan(res, cur, map[string]any{"record": next}, critical, reason))
		return
	}
	if !rt.requireHubStepUp(w, r, digitalOceanHubID, critical, reason) {
		return
	}
	rec, err := hub.UpdateRecord(r.Context(), domain, id, next)
	rt.auditDigitalOceanWrite(r, auditDigitalOceanRecordPrefix+"update", res, err)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean update record", err)
		return
	}
	writeJSON(w, http.StatusOK, digitalOceanWriteResult{Resource: res, Actions: []dohub.Action{}, Record: &rec})
}

func (rt *Router) handleDigitalOceanRecordDelete(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	var body struct {
		DryRun bool `json:"dry_run"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON")
		return
	}
	domain, id := r.PathValue("domain"), r.PathValue("id")
	cur, err := hub.GetRecord(r.Context(), domain, id)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean get record", err)
		return
	}
	res := digitalOceanRecordResource(domain, cur)
	if wantsDryRun(r, body.DryRun) {
		writeJSON(w, http.StatusOK, newDigitalOceanPlan(res, cur, map[string]any{"delete": true}, true, digitalOceanRecordReason))
		return
	}
	if !rt.requireHubStepUp(w, r, digitalOceanHubID, true, digitalOceanRecordReason) {
		return
	}
	err = hub.DeleteRecord(r.Context(), domain, id)
	rt.auditDigitalOceanWrite(r, auditDigitalOceanRecordPrefix+"delete", res, err)
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean delete record", err)
		return
	}
	writeJSON(w, http.StatusOK, digitalOceanWriteResult{Resource: res, Actions: []dohub.Action{}})
}

func (rt *Router) handleGetDigitalOceanAction(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	act, err := hub.GetAction(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.digitalOceanWriteError(w, "api: digitalocean get action", err)
		return
	}
	writeJSON(w, http.StatusOK, act)
}

// digitalOceanTagsGuardFirewall reports whether removing these tags takes the droplet out of a firewall that targets it by tag.
func digitalOceanTagsGuardFirewall(ctx context.Context, hub DigitalOceanHubService, remove []string) (bool, error) {
	if len(remove) == 0 {
		return false, nil
	}
	fws, err := hub.Inventory(ctx, dohub.KindFirewalls, "")
	if err != nil {
		return false, err
	}
	for _, fw := range fws {
		for _, t := range fw.Tags {
			if dohub.ContainsTag(remove, t) {
				return true, nil
			}
		}
	}
	return false, nil
}
