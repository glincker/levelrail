package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Rollout states.
const (
	RolloutPendingVerify = "pending_verify"
	RolloutConfirmed     = "confirmed"
	RolloutClosing       = "closing"
	RolloutClosed        = "closed"
	RolloutReverting     = "reverting"
	RolloutReverted      = "reverted"
	RolloutFailed        = "failed"
)

// Rollout step statuses.
const (
	StepStatusPending  = "pending"
	StepStatusApplied  = "applied"
	StepStatusSkipped  = "skipped"
	StepStatusFailed   = "failed"
	StepStatusReverted = "reverted"
)

// RolloutStep is the public view of one applied plan step.
type RolloutStep struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// Manual steps are commands the operator runs on the host; Commands lists them.
	Manual   bool     `json:"manual,omitempty"`
	Commands []string `json:"commands,omitempty"`
}

// Rollout is the answer of the apply, confirm, close-ports and rollback endpoints.
type Rollout struct {
	ID          string        `json:"id"`
	State       string        `json:"state"`
	PlanID      string        `json:"plan_id"`
	Hostname    string        `json:"hostname"`
	ExpiresAt   *string       `json:"expires_at"`
	Steps       []RolloutStep `json:"steps"`
	ConfirmHost string        `json:"confirm_host"`
	// ServiceTokenSecret is set on the apply answer only and never stored.
	ServiceTokenSecret string `json:"service_token_secret,omitempty"`
}

// StoredStep is a rollout step plus the Cloudflare ids needed to undo it; refs never leave the server.
type StoredStep struct {
	RolloutStep
	Refs map[string]string `json:"refs,omitempty"`
}

// RolloutState is what the rollout row keeps beside its steps. It holds ids and the Access audience, never a secret.
type RolloutState struct {
	Target           string       `json:"target"`
	App              string       `json:"app,omitempty"`
	Zone             string       `json:"zone"`
	AccountID        string       `json:"account_id,omitempty"`
	ZoneID           string       `json:"zone_id,omitempty"`
	TunnelID         string       `json:"tunnel_id,omitempty"`
	AuthDomain       string       `json:"auth_domain,omitempty"`
	AUD              string       `json:"aud,omitempty"`
	AccessAppID      string       `json:"access_app_id,omitempty"`
	ConnectorStarted bool         `json:"connector_started,omitempty"`
	Steps            []StoredStep `json:"steps"`
}

// PublicSteps returns the steps without their refs.
func (s RolloutState) PublicSteps() []RolloutStep {
	// ref: d220a420f792
	out := make([]RolloutStep, len(s.Steps))
	for i, st := range s.Steps {
		out[i] = st.RolloutStep
	}
	return out
}

// Step returns the stored step of a kind, or nil.
func (s *RolloutState) Step(id string) *StoredStep {
	for i := range s.Steps {
		if s.Steps[i].ID == id {
			return &s.Steps[i]
		}
	}
	return nil
}

// ApplyInput is everything the applier reads from a stored plan.
type ApplyInput struct {
	Hostname  string
	Zone      string
	Access    ProtectAccessRule
	Bypass    []string
	TokenName string
	Steps     []ProtectStep
}

// ErrBadPlan marks a stored plan that cannot be applied.
var ErrBadPlan = errors.New("stored protect plan is not readable")

// ParsePlan reads the stored plan row back into the inputs the applier needs.
func ParsePlan(p store.HubProtectPlan) (ApplyInput, error) {
	var steps []ProtectStep
	if err := json.Unmarshal(p.Steps, &steps); err != nil {
		return ApplyInput{}, ErrBadPlan
	}
	in := ApplyInput{Hostname: p.Hostname, Zone: p.Zone, Steps: steps, TokenName: "levelrail-" + strings.ReplaceAll(p.Hostname, ".", "-")}
	for _, s := range steps {
		raw, _ := json.Marshal(s.After)
		switch s.Kind {
		case StepAccessPolicy:
			_ = json.Unmarshal(raw, &in.Access)
		case StepBypass:
			_ = json.Unmarshal(raw, &in.Bypass)
		case StepServiceToken:
			var n string
			if json.Unmarshal(raw, &n) == nil && n != "" {
				in.TokenName = n
			}
		}
	}
	return in, nil
}

// NewRolloutState lists every plan step as pending.
func NewRolloutState(p store.HubProtectPlan, in ApplyInput) RolloutState {
	st := RolloutState{Target: p.Target, App: p.App, Zone: p.Zone, Steps: []StoredStep{}}
	for _, s := range in.Steps {
		st.Steps = append(st.Steps, StoredStep{RolloutStep: RolloutStep{ID: s.Kind, Status: StepStatusPending}})
	}
	return st
}

// Applier writes the protect steps to Cloudflare through the console client. Every created object carries the managed marker.
type Applier struct {
	C         *Console
	AccountID string
	// Origin is the URL the tunnel forwards the hostname to, as seen from the connector.
	Origin string
	// OriginTLS says how the connector reaches an HTTPS origin for a hostname; nil for plain HTTP.
	OriginTLS   func(ctx context.Context, hostname string) *OriginSettings
	ResolveZone func(ctx context.Context, zone string) (string, error)
	// StartConnector stores the connector token and switches the local connector on; the token is never returned or logged.
	StartConnector func(ctx context.Context, token string) error
	StopConnector  func(ctx context.Context) error
	// ConnectorTunnelID names the tunnel the local connector already runs.
	ConnectorTunnelID func(ctx context.Context) (string, error)
}

// IDResult is the id, and audience tag where it has one, of a Cloudflare object.
type IDResult struct {
	ID  string `json:"id"`
	AUD string `json:"aud"`
}

func (a *Applier) acct(path string) string {
	return "/accounts/" + url.PathEscape(a.AccountID) + path
}

// Apply runs every step except verify and close_ports in plan order. On error the caller reverts what was applied.
func (a *Applier) Apply(ctx context.Context, in ApplyInput, st *RolloutState) (secret string, err error) {
	st.AccountID = a.AccountID
	for i := range st.Steps {
		step := &st.Steps[i]
		if step.ID == StepVerify || step.ID == StepClosePorts {
			continue
		}
		var s string
		s, err = a.applyStep(ctx, in, st, step)
		if err != nil {
			step.Status, step.Error = StepStatusFailed, err.Error()
			return "", err
		}
		if s != "" {
			secret = s
		}
		step.Status = StepStatusApplied
	}
	return secret, nil
}

func (a *Applier) applyStep(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) (string, error) {
	step.Refs = map[string]string{}
	switch step.ID {
	case StepTunnel:
		return "", a.createTunnel(ctx, in, st, step)
	case StepDNS:
		return "", a.createDNS(ctx, in, st, step)
	case StepAccessApp:
		return "", a.createAccessApp(ctx, in, st, step)
	case StepAccessPolicy:
		return "", a.createPolicy(ctx, in, st, step)
	case StepServiceToken:
		return a.createServiceToken(ctx, in, st, step)
	case StepBypass:
		return "", a.createBypass(ctx, in, st, step)
	}
	return "", fmt.Errorf("unknown protect step %q", step.ID)
}

// originRule is the ingress rule that sends the hostname to this server.
func (a *Applier) originRule(ctx context.Context, hostname string) cfIngressRule {
	r := cfIngressRule{Hostname: hostname, Service: a.Origin}
	if a.OriginTLS != nil {
		r.Origin = a.OriginTLS(ctx, hostname)
	}
	return r
}

func (a *Applier) createTunnel(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) error {
	var t IDResult
	if err := a.C.Do(ctx, http.MethodPost, a.acct("/cfd_tunnel"), nil, map[string]any{"name": "levelrail-" + in.Hostname, "config_src": "cloudflare"}, &t); err != nil {
		return err
	}
	step.Refs["tunnel_id"], st.TunnelID = t.ID, t.ID
	cfg := map[string]any{"config": map[string]any{"ingress": mergeIngress(nil, []cfIngressRule{a.originRule(ctx, in.Hostname)})}}
	if err := a.C.Do(ctx, http.MethodPut, a.acct("/cfd_tunnel/"+url.PathEscape(t.ID)+"/configurations"), nil, cfg, nil); err != nil {
		return err
	}
	if a.StartConnector == nil {
		return nil
	}
	var token string
	if err := a.C.Do(ctx, http.MethodGet, a.acct("/cfd_tunnel/"+url.PathEscape(t.ID)+"/token"), nil, nil, &token); err != nil {
		return err
	}
	if err := a.StartConnector(ctx, token); err != nil {
		return err
	}
	st.ConnectorStarted = true
	return nil
}

// routeConnector points the running connector's tunnel at this server for the hostname.
func (a *Applier) routeConnector(ctx context.Context, in ApplyInput, step *StoredStep) (string, error) {
	if a.ConnectorTunnelID == nil {
		return "", errors.New("this server runs no tunnel to point the hostname at")
	}
	id, err := a.ConnectorTunnelID(ctx)
	if err != nil {
		return "", err
	}
	t := &TunnelClient{C: a.C, AccountID: a.AccountID}
	rules, err := t.ingress(ctx, id)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(rules, func(r cfIngressRule) bool { return strings.EqualFold(r.Hostname, in.Hostname) }) {
		return id, nil
	}
	if err := t.putIngress(ctx, id, append(rules, a.originRule(ctx, in.Hostname))); err != nil {
		return "", err
	}
	step.Refs["route_tunnel_id"], step.Refs["route_hostname"], step.Refs["route_service"] = id, in.Hostname, a.Origin
	return id, nil
}

// unroute removes the ingress rule routeConnector added. A rule repointed since then is someone else's.
func (a *Applier) unroute(ctx context.Context, id, hostname, service string) error {
	if service == "" {
		service = a.Origin
	}
	t := &TunnelClient{C: a.C, AccountID: a.AccountID}
	rules, err := t.ingress(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	n := len(rules)
	rules = slices.DeleteFunc(rules, func(r cfIngressRule) bool { return strings.EqualFold(r.Hostname, hostname) && r.Service == service })
	if len(rules) == n {
		return nil
	}
	return t.putIngress(ctx, id, rules)
}

func (a *Applier) createDNS(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) error {
	tid := st.TunnelID
	if tid == "" {
		var err error
		if tid, err = a.routeConnector(ctx, in, step); err != nil {
			return err
		}
	}
	zid, err := a.ResolveZone(ctx, in.Zone)
	if err != nil {
		return err
	}
	st.ZoneID = zid
	var rec IDResult
	body := map[string]any{"type": "CNAME", "name": in.Hostname, "content": tid + tunnelCNAMESuffix, "proxied": true, "comment": WithMarker("")}
	if err := a.C.Do(ctx, http.MethodPost, "/zones/"+url.PathEscape(zid)+"/dns_records", nil, body, &rec); err != nil {
		return err
	}
	step.Refs["record_id"] = rec.ID
	return nil
}

func (a *Applier) access() *AccessClient { return &AccessClient{C: a.C, AccountID: a.AccountID} }

func (a *Applier) createAccessApp(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) error {
	team, err := a.access().TeamDomain(ctx)
	if err != nil {
		return err
	}
	st.AuthDomain = team
	app, err := a.access().CreateApp(ctx, in.Hostname+" "+ManagedMarker, in.Hostname, "24h")
	if err != nil {
		return err
	}
	step.Refs["app_id"], st.AccessAppID, st.AUD = app.ID, app.ID, app.AUD
	return nil
}

func accessInclude(r ProtectAccessRule) []map[string]any {
	inc := []map[string]any{}
	for _, e := range r.Emails {
		inc = append(inc, map[string]any{"email": map[string]string{"email": e}})
	}
	for _, d := range r.EmailDomains {
		inc = append(inc, map[string]any{"email_domain": map[string]string{"domain": d}})
	}
	for _, id := range r.IDPIDs {
		inc = append(inc, map[string]any{"login_method": map[string]string{"id": id}})
	}
	return inc
}

func (a *Applier) policyPath(appID string) string {
	return a.acct("/access/apps/" + url.PathEscape(appID) + "/policies")
}

func (a *Applier) createPolicy(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) error {
	if st.AccessAppID == "" {
		return errors.New("no Access application to attach the policy to")
	}
	pid, err := a.access().CreateAllowPolicy(ctx, st.AccessAppID, in.Access)
	if err != nil {
		return err
	}
	step.Refs["policy_id"], step.Refs["app_id"] = pid, st.AccessAppID
	return nil
}

func (a *Applier) createServiceToken(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) (string, error) {
	var tok struct {
		ID           string `json:"id"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := a.C.Do(ctx, http.MethodPost, a.acct("/access/service_tokens"), nil, map[string]any{"name": in.TokenName, "duration": "8760h"}, &tok); err != nil {
		return "", err
	}
	step.Refs["token_id"] = tok.ID
	if st.AccessAppID == "" {
		return "", errors.New("no Access application for the service token policy")
	}
	var p IDResult
	body := map[string]any{"name": "service token " + ManagedMarker, "decision": "non_identity", "include": []map[string]any{{"service_token": map[string]string{"token_id": tok.ID}}}, "precedence": 2}
	if err := a.C.Do(ctx, http.MethodPost, a.policyPath(st.AccessAppID), nil, body, &p); err != nil {
		return "", err
	}
	step.Refs["policy_id"], step.Refs["app_id"] = p.ID, st.AccessAppID
	return tok.ClientSecret, nil
}

func (a *Applier) createBypass(ctx context.Context, in ApplyInput, _ *RolloutState, step *StoredStep) error {
	var ids []string
	step.Refs["app_ids"] = ""
	for _, path := range in.Bypass {
		domain := in.Hostname + path
		if strings.HasSuffix(path, "/") {
			domain += "*"
		}
		var app IDResult
		body := map[string]any{"name": "bypass " + path + " " + ManagedMarker, "domain": domain, "type": "self_hosted"}
		if err := a.C.Do(ctx, http.MethodPost, a.acct("/access/apps"), nil, body, &app); err != nil {
			return err
		}
		ids = append(ids, app.ID)
		step.Refs["app_ids"] = strings.Join(ids, ",")
		pol := map[string]any{"name": "bypass " + ManagedMarker, "decision": "bypass", "include": []map[string]any{{"everyone": map[string]any{}}}, "precedence": 1}
		if err := a.C.Do(ctx, http.MethodPost, a.policyPath(app.ID), nil, pol, nil); err != nil {
			return err
		}
	}
	return nil
}

// del treats a missing object as already gone, so a retried rollback finishes.
func (a *Applier) del(ctx context.Context, path string) error {
	err := a.C.Do(ctx, http.MethodDelete, path, nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// errAccessKept marks a sign-in left in place because the hostname may still be reachable.
var errAccessKept = errors.New("kept: the DNS record or route could not be removed, so the sign-in stays in front of the hostname")

func isAccessStep(id string) bool {
	return id == StepAccessApp || id == StepAccessPolicy || id == StepServiceToken
}

// Revert undoes the applied and half-applied steps and keeps going past failures. The hostname is taken
// down first, and the sign-in in front of it only once that worked. It returns how many steps remain.
func (a *Applier) Revert(ctx context.Context, st *RolloutState) int {
	failed, exposed := 0, false
	for _, access := range []bool{false, true} {
		for i := len(st.Steps) - 1; i >= 0; i-- {
			step := &st.Steps[i]
			if isAccessStep(step.ID) != access || (step.Status != StepStatusApplied && (step.Status != StepStatusFailed || len(step.Refs) == 0)) {
				continue
			}
			err := errAccessKept
			if !access || !exposed {
				err = a.revertStep(ctx, st, step)
			}
			if err != nil {
				step.Status, step.Error = StepStatusFailed, err.Error()
				exposed = exposed || step.ID == StepDNS
				failed++
				continue
			}
			step.Status, step.Error = StepStatusReverted, ""
		}
	}
	return failed
}

func (a *Applier) revertStep(ctx context.Context, st *RolloutState, step *StoredStep) error {
	r := step.Refs
	switch step.ID {
	case StepBypass:
		for _, id := range strings.Split(r["app_ids"], ",") {
			if id == "" {
				continue
			}
			if err := a.del(ctx, a.acct("/access/apps/"+url.PathEscape(id))); err != nil {
				return err
			}
		}
	case StepServiceToken:
		if r["policy_id"] != "" {
			if err := a.del(ctx, a.policyPath(r["app_id"])+"/"+url.PathEscape(r["policy_id"])); err != nil {
				return err
			}
		}
		if r["token_id"] != "" {
			return a.del(ctx, a.acct("/access/service_tokens/"+url.PathEscape(r["token_id"])))
		}
	case StepAccessPolicy:
		if r["policy_id"] != "" {
			return a.del(ctx, a.policyPath(r["app_id"])+"/"+url.PathEscape(r["policy_id"]))
		}
	case StepAccessApp:
		if r["app_id"] != "" {
			return a.del(ctx, a.acct("/access/apps/"+url.PathEscape(r["app_id"])))
		}
	case StepDNS:
		if r["record_id"] != "" && st.ZoneID != "" {
			if err := a.del(ctx, "/zones/"+url.PathEscape(st.ZoneID)+"/dns_records/"+url.PathEscape(r["record_id"])); err != nil {
				return err
			}
		}
		if r["route_tunnel_id"] != "" {
			return a.unroute(ctx, r["route_tunnel_id"], r["route_hostname"], r["route_service"])
		}
	case StepTunnel:
		if st.ConnectorStarted && a.StopConnector != nil {
			if err := a.StopConnector(ctx); err != nil {
				return err
			}
			st.ConnectorStarted = false
		}
		if r["tunnel_id"] != "" {
			return a.del(ctx, a.acct("/cfd_tunnel/"+url.PathEscape(r["tunnel_id"])))
		}
	}
	return nil
}

// ClosePortsCommands are the host firewall commands that stop outside access to the ports; run them on the host.
func ClosePortsCommands(ports []int) []string {
	out := []string{}
	for _, p := range ports {
		out = append(out, fmt.Sprintf("ufw deny %d/tcp", p))
	}
	for _, p := range ports {
		out = append(out, fmt.Sprintf("nft add rule inet filter input tcp dport %d iifname != \"lo\" drop", p))
	}
	return out
}

// ClosePortsBindHint is the live-visible way: bind the dashboard to loopback and restart.
func ClosePortsBindHint(port int) string {
	return fmt.Sprintf("set APP_HTTP_ADDR=127.0.0.1:%d and restart the control plane", port)
}
