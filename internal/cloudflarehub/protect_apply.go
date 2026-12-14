package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	Origin      string
	ResolveZone func(ctx context.Context, zone string) (string, error)
	// StartConnector stores the connector token and switches the local connector on; the token is never returned or logged.
	StartConnector func(ctx context.Context, token string) error
	StopConnector  func(ctx context.Context) error
}

type idResult struct {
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

func (a *Applier) createTunnel(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) error {
	var t idResult
	if err := a.C.Do(ctx, http.MethodPost, a.acct("/cfd_tunnel"), nil, map[string]any{"name": "levelrail-" + in.Hostname, "config_src": "cloudflare"}, &t); err != nil {
		return err
	}
	step.Refs["tunnel_id"], st.TunnelID = t.ID, t.ID
	cfg := map[string]any{"config": map[string]any{"ingress": []map[string]any{
		{"hostname": in.Hostname, "service": a.Origin},
		{"service": "http_status:404"},
	}}}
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

// tunnelID finds the tunnel a DNS record should point at when no tunnel step ran.
func (a *Applier) tunnelID(ctx context.Context, st *RolloutState) (string, error) {
	if st.TunnelID != "" {
		return st.TunnelID, nil
	}
	list, err := ListAll[idResult](ctx, a.C, a.acct("/cfd_tunnel"), url.Values{"is_deleted": {"false"}})
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "", errors.New("no tunnel exists to point the hostname at")
	}
	return list[0].ID, nil
}

func (a *Applier) createDNS(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) error {
	tid, err := a.tunnelID(ctx, st)
	if err != nil {
		return err
	}
	zid, err := a.ResolveZone(ctx, in.Zone)
	if err != nil {
		return err
	}
	st.ZoneID = zid
	var rec idResult
	body := map[string]any{"type": "CNAME", "name": in.Hostname, "content": tid + tunnelCNAMESuffix, "proxied": true, "comment": WithMarker("")}
	if err := a.C.Do(ctx, http.MethodPost, "/zones/"+url.PathEscape(zid)+"/dns_records", nil, body, &rec); err != nil {
		return err
	}
	step.Refs["record_id"] = rec.ID
	return nil
}

func (a *Applier) createAccessApp(ctx context.Context, in ApplyInput, st *RolloutState, step *StoredStep) error {
	var org struct {
		AuthDomain string `json:"auth_domain"`
	}
	if err := a.C.Do(ctx, http.MethodGet, a.acct("/access/organizations"), nil, nil, &org); err != nil {
		return err
	}
	if org.AuthDomain == "" {
		return errors.New("cloudflare access is not set up for this account: no team domain")
	}
	st.AuthDomain = org.AuthDomain
	var app idResult
	body := map[string]any{"name": in.Hostname + " " + ManagedMarker, "domain": in.Hostname, "type": "self_hosted", "session_duration": "24h"}
	if err := a.C.Do(ctx, http.MethodPost, a.acct("/access/apps"), nil, body, &app); err != nil {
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
	var p idResult
	body := map[string]any{"name": "allow sign-ins " + ManagedMarker, "decision": "allow", "include": accessInclude(in.Access), "precedence": 1}
	if err := a.C.Do(ctx, http.MethodPost, a.policyPath(st.AccessAppID), nil, body, &p); err != nil {
		return err
	}
	step.Refs["policy_id"], step.Refs["app_id"] = p.ID, st.AccessAppID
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
	var p idResult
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
		var app idResult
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

// Revert undoes the applied and half-applied steps in reverse order and keeps going past failures.
// It returns how many steps could not be undone.
func (a *Applier) Revert(ctx context.Context, st *RolloutState) int {
	failed := 0
	for i := len(st.Steps) - 1; i >= 0; i-- {
		step := &st.Steps[i]
		if step.Status != StepStatusApplied && (step.Status != StepStatusFailed || len(step.Refs) == 0) {
			continue
		}
		if err := a.revertStep(ctx, st, step); err != nil {
			step.Status, step.Error = StepStatusFailed, err.Error()
			failed++
			continue
		}
		step.Status, step.Error = StepStatusReverted, ""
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
			return a.del(ctx, "/zones/"+url.PathEscape(st.ZoneID)+"/dns_records/"+url.PathEscape(r["record_id"]))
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
