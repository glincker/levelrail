package cloudflarehub

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// Protect targets, finding severities and TLS states shared by the status and plan answers.
const (
	ProtectTargetDashboard = "dashboard"
	ProtectTargetApp       = "app"

	SeverityInfo     = "info"
	SeverityWarn     = "warn"
	SeverityCritical = "critical"

	TLSNone  = "none"
	TLSSelf  = "self"
	TLSValid = "valid"

	// suggestionProtect tells the dashboard to offer the protect action on a finding.
	suggestionProtect = "protect"
	tunnelCNAMESuffix = ".cfargotunnel.com"
)

// Protect step kinds, in the order a plan lists them.
const (
	StepTunnel       = "tunnel"
	StepDNS          = "dns"
	StepAccessApp    = "access_app"
	StepAccessPolicy = "access_policy"
	StepServiceToken = "service_token"
	StepBypass       = "bypass"
	StepVerify       = "verify"
	StepClosePorts   = "close_ports"
)

// KindAccessApps is the inventory kind the Access list fills; until it has run, access is reported as not checked.
const KindAccessApps = "access_apps"

// ProtectStore is the plan and rollout persistence the protect endpoints need; *store.DB implements it.
type ProtectStore interface {
	SaveHubProtectPlan(ctx context.Context, sc store.HubScope, p store.HubProtectPlan) error
	PruneHubProtectPlans(ctx context.Context, sc store.HubScope, before time.Time) error
	LatestHubProtectRollout(ctx context.Context, sc store.HubScope, hostname string) (*store.HubProtectRollout, error)
}

// ErrInvalidProtect marks a plan request the caller must fix.
var ErrInvalidProtect = errors.New("invalid protect request")

var hostnameRe = lazyre.New(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

// ProtectExposure is how a target can be reached right now.
type ProtectExposure struct {
	PublicPorts  []int  `json:"public_ports"`
	BehindTunnel bool   `json:"behind_tunnel"`
	BehindAccess bool   `json:"behind_access"`
	TLS          string `json:"tls"`
}

// ProtectFinding is one thing worth knowing about the exposure.
type ProtectFinding struct {
	ID         string  `json:"id"`
	Severity   string  `json:"severity"`
	Title      string  `json:"title"`
	Detail     string  `json:"detail"`
	Suggestion *string `json:"suggestion"`
}

// ProtectStatus is the answer of the status endpoint.
type ProtectStatus struct {
	Target   string           `json:"target"`
	Hostname *string          `json:"hostname"`
	Exposure ProtectExposure  `json:"exposure"`
	Findings []ProtectFinding `json:"findings"`
	Score    int              `json:"score"`
	Rollout  *Rollout         `json:"rollout"`
}

// DNSFact is one cached DNS record the detection reads.
type DNSFact struct{ Name, Type, Content string }

// ProtectFacts is everything detection and planning read; collecting it is the caller's job, so no network happens here.
type ProtectFacts struct {
	Target      string
	App         string
	Hostname    string
	PublicPorts []int
	TLS         string
	// TunnelConnector is true when the stored cloudflared connector is enabled.
	TunnelConnector bool
	DNS             []DNSFact
	// AccessChecked is false when no Access inventory exists, so absence of an app proves nothing.
	AccessChecked bool
	AccessHosts   []string
}

// tunnelCNAME reports whether the hostname already points at a Cloudflare tunnel.
func (f ProtectFacts) tunnelCNAME() bool {
	// ref: 7a31c7618495
	for _, r := range f.DNS {
		if strings.EqualFold(r.Name, f.Hostname) && strings.EqualFold(r.Type, "CNAME") && strings.HasSuffix(strings.ToLower(r.Content), tunnelCNAMESuffix) {
			return true
		}
	}
	return false
}

func (f ProtectFacts) accessApp() bool {
	return f.AccessChecked && f.Hostname != "" && slices.ContainsFunc(f.AccessHosts, func(h string) bool { return strings.EqualFold(h, f.Hostname) })
}

// DetectProtect derives the exposure and findings; the score is added by the caller through the posture decider.
func DetectProtect(f ProtectFacts) ProtectStatus {
	ports := append([]int{}, f.PublicPorts...)
	slices.Sort(ports)
	tls := f.TLS
	if tls == "" {
		tls = TLSNone
	}
	st := ProtectStatus{
		Target:   f.Target,
		Exposure: ProtectExposure{PublicPorts: ports, BehindTunnel: f.tunnelCNAME(), BehindAccess: f.accessApp(), TLS: tls},
		Findings: []ProtectFinding{},
	}
	if f.Hostname != "" {
		h := f.Hostname
		st.Hostname = &h
	}
	add := func(id, sev, title, detail string, suggest bool) {
		x := ProtectFinding{ID: id, Severity: sev, Title: title, Detail: detail}
		if suggest {
			s := suggestionProtect
			x.Suggestion = &s
		}
		st.Findings = append(st.Findings, x)
	}
	label := "The dashboard"
	if f.Target == ProtectTargetApp {
		label = "App " + f.App
	}
	exposed := len(ports) > 0
	e := st.Exposure
	switch {
	case exposed && !e.BehindAccess:
		add("public_ports_open", SeverityCritical, label+" is open to the internet",
			"Reachable directly on port "+joinPorts(ports)+" with no sign-in gate in front of it.", true)
	case exposed:
		add("public_ports_open", SeverityWarn, "Origin ports are still open",
			"Port "+joinPorts(ports)+" is reachable around the access gate. Close it once the tunnel carries the traffic.", true)
	}
	if f.Hostname == "" {
		add("no_hostname", SeverityInfo, "No hostname set", label+" has no hostname, so a tunnel route cannot point at it yet.", false)
	} else if !e.BehindTunnel {
		add("no_tunnel", SeverityWarn, "No tunnel route for "+f.Hostname, "No cached DNS record sends this hostname through a Cloudflare tunnel.", true)
	}
	switch {
	case !f.AccessChecked:
		add("access_unchecked", SeverityInfo, "Access not checked", "Levelrail has no Cloudflare Access inventory yet, so it cannot tell whether a policy guards this hostname.", false)
	case !e.BehindAccess && f.Hostname != "":
		add("no_access", SeverityWarn, "No Access policy on "+f.Hostname, "No Cloudflare Access application covers this hostname.", true)
	}
	switch {
	case exposed && e.TLS == TLSNone:
		add("tls_none", SeverityWarn, "No certificate on the open port", "Traffic to the origin is not encrypted.", true)
	case e.TLS == TLSSelf:
		add("tls_self", SeverityInfo, "Self-signed certificate", "Browsers will warn unless a tunnel or a trusted certificate fronts this host.", false)
	}
	if !exposed && e.BehindTunnel && e.BehindAccess {
		add("protected", SeverityInfo, "Protected", "Reached only through a tunnel behind an Access policy.", false)
	}
	return st
}

func joinPorts(ports []int) string {
	s := make([]string, len(ports))
	for i, p := range ports {
		s[i] = strconv.Itoa(p)
	}
	return strings.Join(s, ", ")
}

// ProtectAccessRule says who may sign in; at least one list must be set.
type ProtectAccessRule struct {
	Emails       []string `json:"emails,omitempty"`
	EmailDomains []string `json:"email_domains,omitempty"`
	IDPIDs       []string `json:"idp_ids,omitempty"`
}

// ProtectPlanInput is the body of the plan endpoint.
type ProtectPlanInput struct {
	Target   string            `json:"target"`
	App      string            `json:"app,omitempty"`
	Hostname string            `json:"hostname"`
	Zone     string            `json:"zone"`
	Access   ProtectAccessRule `json:"access"`
}

// Validate normalizes the input in place and says what is wrong.
func (in *ProtectPlanInput) Validate() error {
	in.Hostname = strings.ToLower(strings.TrimSpace(in.Hostname))
	in.Zone = strings.ToLower(strings.TrimSpace(in.Zone))
	in.App = strings.TrimSpace(in.App)
	switch in.Target {
	case ProtectTargetDashboard:
		in.App = ""
	case ProtectTargetApp:
		if in.App == "" {
			return fmt.Errorf("%w: app is required for target app", ErrInvalidProtect)
		}
	default:
		return fmt.Errorf("%w: target must be dashboard or app", ErrInvalidProtect)
	}
	if !hostnameRe.MatchString(in.Hostname) {
		return fmt.Errorf("%w: hostname must be a plain domain name such as app.example.com", ErrInvalidProtect)
	}
	if in.Zone == "" {
		return fmt.Errorf("%w: zone is required", ErrInvalidProtect)
	}
	if strings.Contains(in.Zone, ".") && in.Hostname != in.Zone && !strings.HasSuffix(in.Hostname, "."+in.Zone) {
		return fmt.Errorf("%w: hostname %s is not inside zone %s", ErrInvalidProtect, in.Hostname, in.Zone)
	}
	a := &in.Access
	a.Emails, a.EmailDomains, a.IDPIDs = cleanList(a.Emails), cleanList(a.EmailDomains), cleanList(a.IDPIDs)
	if len(a.Emails)+len(a.EmailDomains)+len(a.IDPIDs) == 0 {
		return fmt.Errorf("%w: the access policy needs at least one email, email domain or identity provider", ErrInvalidProtect)
	}
	for _, m := range a.Emails {
		if !strings.Contains(m, "@") {
			return fmt.Errorf("%w: %q is not an email address", ErrInvalidProtect, m)
		}
	}
	for _, d := range a.EmailDomains {
		if strings.Contains(d, "@") || !strings.Contains(d, ".") {
			return fmt.Errorf("%w: %q is not an email domain such as example.com", ErrInvalidProtect, d)
		}
	}
	return nil
}

func cleanList(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// ProtectStep is one change the plan would make; Before and After describe it without secrets.
type ProtectStep struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Critical bool   `json:"critical"`
	Before   any    `json:"before,omitempty"`
	After    any    `json:"after,omitempty"`
}

// ProtectServiceToken names the token the CLI and agents sign in with.
type ProtectServiceToken struct {
	Name string `json:"name"`
}

// ProtectPlan is the answer of the plan endpoint.
type ProtectPlan struct {
	PlanID        string              `json:"plan_id"`
	Steps         []ProtectStep       `json:"steps"`
	BypassPaths   []string            `json:"bypass_paths"`
	ServiceToken  ProtectServiceToken `json:"service_token"`
	RevertMinutes int                 `json:"revert_minutes"`
}

// BuildProtectPlan lists the steps still needed; steps already satisfied by the facts are left out. It writes nothing.
func BuildProtectPlan(id string, in ProtectPlanInput, f ProtectFacts, bypass []string, revertMinutes int) ProtectPlan {
	host := in.Hostname
	p := ProtectPlan{
		PlanID: id, Steps: []ProtectStep{}, BypassPaths: append([]string{}, bypass...),
		ServiceToken:  ProtectServiceToken{Name: "levelrail-" + strings.ReplaceAll(host, ".", "-")},
		RevertMinutes: revertMinutes,
	}
	add := func(kind, title, detail string, critical bool, before, after any) {
		p.Steps = append(p.Steps, ProtectStep{ID: kind, Kind: kind, Title: title, Detail: detail, Critical: critical, Before: before, After: after})
	}
	// The sign-in exists before anything makes the hostname reachable.
	if !f.accessApp() {
		add(StepAccessApp, "Create an Access application", "Put "+host+" behind Cloudflare Access so nobody reaches it without signing in.", false, "no application", host)
	}
	add(StepAccessPolicy, "Allow your sign-ins", "Allow "+describeAccess(in.Access)+" and deny everyone else.", false, nil, in.Access)
	add(StepServiceToken, "Create a service token", "A token named "+p.ServiceToken.Name+" lets the CLI and agents pass Access. Its secret is shown only once, so copy it then.", false, nil, p.ServiceToken.Name)
	if len(p.BypassPaths) > 0 {
		add(StepBypass, "Keep machine paths reachable", "Skip the sign-in for "+strings.Join(p.BypassPaths, ", ")+" so health checks and webhooks keep working. Each has its own token or signature check.", false, nil, p.BypassPaths)
	}
	// Other tunnels on the account do not serve this host, so they never count.
	if !f.TunnelConnector && !f.tunnelCNAME() {
		add(StepTunnel, "Create a tunnel", "Create a Cloudflare tunnel and start its connector so traffic reaches this host without an open port.", false, "none", "tunnel")
	}
	if !f.tunnelCNAME() {
		add(StepDNS, "Point "+host+" at the tunnel", "Create a proxied CNAME for "+host+" in zone "+in.Zone+" that targets the tunnel.", false, "no tunnel record", "CNAME to tunnel")
	}
	add(StepVerify, "Check through "+host, "Request "+host+" through Cloudflare and confirm it answers behind Access before anything is closed.", false, nil, nil)
	if len(f.PublicPorts) > 0 {
		add(StepClosePorts, "Close the open ports", "Stop listening on "+joinPorts(f.PublicPorts)+" outside the machine. Reverts on its own unless you confirm within "+strconv.Itoa(revertMinutes)+" minutes.", true, f.PublicPorts, "loopback only")
	}
	return p
}

func describeAccess(a ProtectAccessRule) string {
	var parts []string
	if len(a.Emails) > 0 {
		parts = append(parts, strings.Join(a.Emails, ", "))
	}
	for _, d := range a.EmailDomains {
		parts = append(parts, "@"+d)
	}
	if len(a.IDPIDs) > 0 {
		parts = append(parts, strconv.Itoa(len(a.IDPIDs))+" identity provider(s)")
	}
	return strings.Join(parts, ", ")
}
