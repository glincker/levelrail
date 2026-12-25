package appaddr

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/privnet"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Problems a finding can carry, most important first.
const (
	ProblemTargetStopped = "target_stopped"
	ProblemBrowser       = "browser_internal"
	ProblemLoopback      = "loopback"
	ProblemOtherServer   = "other_server"
	ProblemUnknownName   = "unknown_name"
	ProblemWrongPort     = "wrong_port"
	ProblemNotConnected  = "not_connected"
	ProblemPublicDomain  = "public_domain"
)

// Reasons a finding has no automatic fix.
const (
	NoFixNoDomain    = "browser_no_domain"
	NoFixAmbiguous   = "ambiguous_target"
	NoFixNoTarget    = "no_target"
	NoFixStopped     = "target_stopped"
	NoFixHint        = "hint_only"
	NoFixNoName      = "no_name"
	NoFixMeshOff     = "mesh_off"
	NoFixNoPublished = "no_published_port"
	NoFixMeshHidden  = "mesh_hidden"
	NoFixNoNetworks  = "networks_off"
	NoFixHostNetwork = "host_network"
)

// Severities.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

const reservedDatabasePrefix = "db-"

// World is everything an analysis reads.
type World struct {
	Apps     []store.App
	Services []store.DesiredService
	Networks []privnet.Network
	Rules    []privnet.Rule
	// NetworksOff means allow rules cannot be added on this control plane.
	NetworksOff bool
	Databases   []string
	LocalNodeID string
	MeshZone    string
}

// Finding is one wrong address. It never holds the whole value.
type Finding struct {
	ID       string
	App      string
	AppID    string
	Key      string
	Scheme   string
	Host     string
	Port     int
	Kind     string
	Problems []string
	Severity string

	Target      string
	TargetAppID string
	TargetPort  int

	// The fix: empty NewHost means the value stays as it is.
	NewScheme string
	NewHost   string
	NewPort   int
	NeedsRule bool
	// NeedsCheck means only a failed connection proves the finding: apps may listen on undeclared ports.
	NeedsCheck bool
	NoFix      string

	spans []Ref
}

// Fixable reports whether the finding has an automatic fix.
func (f Finding) Fixable() bool { return f.NoFix == "" && (f.NewHost != "" || f.NeedsRule) }

// ChangesValue reports whether the fix rewrites the variable.
func (f Finding) ChangesValue() bool {
	// ref: 96d12f495ed0
	return f.NewHost != "" && (f.NewHost != f.Host || f.NewPort != f.Port || f.NewScheme != f.Scheme)
}

// LeavesPort reports a fix that keeps a port only a new check can judge.
func (f Finding) LeavesPort() bool {
	return slices.Contains(f.Problems, ProblemWrongPort) && f.NewPort == f.Port
}

// Explain is the one plain sentence saying what is wrong.
func (f Finding) Explain() string {
	at := net.JoinHostPort(f.Host, strconv.Itoa(f.Port))
	lead := fmt.Sprintf("%s calls %s in %s", f.App, at, f.Key)
	switch f.Kind {
	case ProblemTargetStopped:
		return lead + ", but " + f.Target + " is stopped."
	case ProblemBrowser:
		return lead + ", which a visitor's browser cannot reach."
	case ProblemLoopback:
		return lead + ", and inside a container that means " + f.App + " itself."
	case ProblemOtherServer:
		return lead + ", but " + f.Target + " runs on another server."
	case ProblemUnknownName:
		return lead + ", and no app it can reach answers to that name."
	case ProblemPublicDomain:
		return lead + ", the public address of " + f.Target + ", which runs next to it."
	case ProblemWrongPort:
		s := fmt.Sprintf("%s, but %s listens on %d", lead, f.Target, f.TargetPort)
		if slices.Contains(f.Problems, ProblemNotConnected) {
			s += " and the two are not connected"
		}
		return s + "."
	case ProblemNotConnected:
		return lead + ", but it and " + f.Target + " are not connected."
	}
	return lead + "."
}

type analyzer struct {
	w         World
	nets      []privnet.Network
	connected map[[2]string]bool
	hidden    map[string]bool
}

// Analyze returns the findings of every service, ordered by app and key.
func Analyze(w World) []Finding {
	a := analyzer{w: w, connected: map[[2]string]bool{}, hidden: privnet.MeshHidden(w.Networks, w.Rules)}
	evalApps := make([]privnet.App, 0, len(w.Apps))
	for _, app := range w.Apps {
		evalApps = append(evalApps, privnet.App{ID: app.ID, Name: app.Name, ProjectID: app.ProjectID})
	}
	for _, e := range privnet.Evaluate(evalApps, w.Networks, w.Rules) {
		if e.Allowed {
			a.connected[pair(e.A, e.B)] = true
		}
	}
	var out []Finding
	for i := range w.Services {
		out = append(out, a.service(&w.Services[i])...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].App != out[j].App {
			return out[i].App < out[j].App
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func pair(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}

func appID(s *store.DesiredService) string {
	if s.AppID != "" {
		return s.AppID
	}
	return s.Name
}

// stackName is the short name siblings use, "" for a single service app.
func stackName(s *store.DesiredService) string {
	if short, ok := strings.CutPrefix(s.Name, appID(s)+"-"); ok {
		return short
	}
	return ""
}

func (a *analyzer) service(s *store.DesiredService) []Finding {
	var out []Finding
	for _, key := range sortedKeys(s.Env) {
		seen := map[string]int{}
		for _, ref := range Parse(key, s.Env[key]) {
			f, ok := a.check(s, key, ref)
			if !ok {
				continue
			}
			f.ID = findingID(f)
			if at, dup := seen[f.ID]; dup {
				out[at].spans = append(out[at].spans, ref)
				continue
			}
			f.spans = []Ref{ref}
			seen[f.ID] = len(out)
			out = append(out, f)
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func findingID(f Finding) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{f.App, f.Key, f.Scheme, f.Host, strconv.Itoa(f.Port), strings.Join(f.Problems, ",")}, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// matches lists the services that answer to host, or serve it as a public domain.
func (a *analyzer) matches(caller *store.DesiredService, host string) (byName, byDomain []*store.DesiredService) {
	for i := range a.w.Services {
		t := &a.w.Services[i]
		names := append([]string{t.Name, appID(t)}, t.InternalDNSNames...)
		if short := stackName(t); short != "" {
			names = append(names, short)
		}
		if a.w.MeshZone != "" {
			names = append(names, application.DatabaseHost(t.Name, a.w.MeshZone))
		}
		if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, host) }) {
			byName = append(byName, t)
		}
		if slices.ContainsFunc(t.Domains, func(n string) bool { return strings.EqualFold(n, host) }) {
			byDomain = append(byDomain, t)
		}
	}
	return narrow(caller, byName), narrow(caller, byDomain)
}

// narrow prefers the caller's own app, then its project.
func narrow(caller *store.DesiredService, in []*store.DesiredService) []*store.DesiredService {
	for _, same := range []func(*store.DesiredService) bool{
		func(t *store.DesiredService) bool { return appID(t) == appID(caller) },
		func(t *store.DesiredService) bool { return t.ProjectID == caller.ProjectID },
	} {
		var out []*store.DesiredService
		for _, t := range in {
			if same(t) {
				out = append(out, t)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return in
}

func listensOn(s *store.DesiredService, port int) bool {
	if s.Port == port {
		return true
	}
	return slices.ContainsFunc(s.PublishedPorts, func(p store.PublishedPort) bool { return p.ContainerPort == port })
}

func hostNetwork(s *store.DesiredService) bool {
	return dockerguard.HasHostNetworkGrant(s.GrantedCaps)
}

func (a *analyzer) check(s *store.DesiredService, key string, ref Ref) (Finding, bool) {
	f := Finding{App: s.Name, AppID: appID(s), Key: key, Scheme: ref.Scheme, Host: ref.Host, Port: ref.Port}
	if ref.Host == "0.0.0.0" || inboundKeyRe.MatchString(key) {
		return f, false
	}
	if IsLoopback(ref.Host) {
		return a.loopback(s, f)
	}
	if slices.ContainsFunc(s.Sidecars, func(sc spec.Sidecar) bool { return strings.EqualFold(sc.Name, ref.Host) }) {
		return f, false
	}
	byName, byDomain := a.matches(s, ref.Host)
	switch {
	case len(byName) == 1:
		found, ok := a.toTarget(s, byName[0], f)
		// Host networking ignores container names and allow rules. A public domain works either way.
		if ok && found.Kind != ProblemBrowser && found.Fixable() && (hostNetwork(s) || hostNetwork(byName[0])) {
			found.NoFix = NoFixHostNetwork
		}
		return found, ok
	case len(byName) > 1:
		if slices.Contains(byName, a.self(s)) {
			return f, false
		}
		return f.with(SeverityWarning, NoFixAmbiguous, ProblemUnknownName), true
	case len(byDomain) == 1:
		return a.publicDomain(s, byDomain[0], f)
	case len(byDomain) > 1:
		return f, false
	}
	// A dotted name or an address is outside the platform. Database names have their own check.
	if strings.Contains(ref.Host, ".") || net.ParseIP(ref.Host) != nil || strings.HasPrefix(ref.Host, reservedDatabasePrefix) || slices.Contains(a.w.Databases, ref.Host) {
		return f, false
	}
	if BrowserKey(key) {
		return f.with(SeverityError, NoFixNoTarget, ProblemBrowser), true
	}
	return f.with(SeverityWarning, NoFixNoTarget, ProblemUnknownName), true
}

func (a *analyzer) self(s *store.DesiredService) *store.DesiredService {
	for i := range a.w.Services {
		if a.w.Services[i].Name == s.Name {
			return &a.w.Services[i]
		}
	}
	return s
}

func (f Finding) with(severity, noFix string, problems ...string) Finding {
	f.Severity, f.NoFix, f.Problems, f.Kind = severity, noFix, problems, problems[0]
	return f
}

func (f Finding) target(t *store.DesiredService) Finding {
	f.Target, f.TargetAppID, f.TargetPort = t.Name, appID(t), t.Port
	return f
}

// loopback reports a container calling itself on a port it does not serve.
func (a *analyzer) loopback(s *store.DesiredService, f Finding) (Finding, bool) {
	if hostNetwork(s) || len(s.Sidecars) > 0 || listensOn(s, f.Port) {
		return f, false
	}
	var found []*store.DesiredService
	for i := range a.w.Services {
		t := &a.w.Services[i]
		if t.Name != s.Name && t.ProjectID == s.ProjectID && listensOn(t, f.Port) {
			found = append(found, t)
		}
	}
	problem := ProblemLoopback
	if BrowserKey(f.Key) {
		problem = ProblemBrowser
	}
	switch {
	case len(found) == 0:
		return f.with(SeverityWarning, NoFixNoTarget, problem), true
	case len(found) > 1:
		return f.with(SeverityWarning, NoFixAmbiguous, problem), true
	}
	t := found[0]
	if problem == ProblemBrowser {
		return a.browser(t, f), true
	}
	if t.Suspended {
		return f.target(t).with(SeverityWarning, NoFixStopped, ProblemLoopback, ProblemTargetStopped), true
	}
	if hostNetwork(t) {
		return f.target(t).with(SeverityWarning, NoFixHostNetwork, ProblemLoopback), true
	}
	f = f.target(t)
	f.NeedsCheck = true
	problems := []string{ProblemLoopback}
	if !a.sameNode(s, t) {
		return a.crossNode(t, f, SeverityWarning, problems), true
	}
	connected := a.isConnected(s, t)
	if !connected {
		problems = append(problems, ProblemNotConnected)
	}
	f = f.with(SeverityWarning, "", problems...)
	names := a.names(s, t)
	if len(names) == 0 {
		f.NoFix = NoFixNoName
		return f, true
	}
	f.NewScheme, f.NewHost, f.NewPort = f.Scheme, names[0], f.Port
	return a.needRule(f, connected), true
}

// browser points a browser variable at the target's public domain, when it has one.
func (a *analyzer) browser(t *store.DesiredService, f Finding) Finding {
	f = f.target(t).with(SeverityError, "", ProblemBrowser)
	if len(t.Domains) == 0 {
		f.NoFix = NoFixNoDomain
		return f
	}
	f.NewScheme, f.NewHost = f.Scheme, t.Domains[0]
	switch f.Scheme {
	case "http":
		f.NewScheme = "https"
	case "ws":
		f.NewScheme = "wss"
	}
	return f
}

func (a *analyzer) publicDomain(s, t *store.DesiredService, f Finding) (Finding, bool) {
	if t.Name == s.Name || BrowserKey(f.Key) || !a.sameNode(s, t) {
		return f, false
	}
	return f.target(t).with(SeverityInfo, NoFixHint, ProblemPublicDomain), true
}

func (a *analyzer) sameNode(s, t *store.DesiredService) bool {
	return application.SameNode(s.NodeID, t.NodeID, a.w.LocalNodeID)
}

func (a *analyzer) isConnected(s, t *store.DesiredService) bool {
	return appID(s) == appID(t) || a.connected[pair(appID(s), appID(t))]
}

// names are the DNS names s would resolve t by once the two are connected, best first.
func (a *analyzer) names(s, t *store.DesiredService) []string {
	short := stackName(t)
	if appID(s) == appID(t) {
		if short == "" {
			short = t.Name
		}
		return append([]string{short}, t.InternalDNSNames...)
	}
	members := []string{appID(s), appID(t)}
	published := privnet.Names(members, a.w.Apps, a.w.Services).App(appID(t))
	candidates := append([]string{appID(t)}, t.InternalDNSNames...)
	if short != "" {
		// The app name reaches any service of a stack, so the service's own name goes first.
		candidates = append([]string{short}, candidates[1:]...)
	}
	var out []string
	for _, name := range candidates {
		if slices.Contains(published, name) {
			out = append(out, name)
		}
	}
	return out
}

func (a *analyzer) needRule(f Finding, connected bool) Finding {
	if connected {
		return f
	}
	if a.w.NetworksOff {
		f.NoFix = NoFixNoNetworks
		return f
	}
	f.NeedsRule = true
	return f
}

// crossNode handles apps on two servers, which only reach each other by mesh name and a published port.
func (a *analyzer) crossNode(t *store.DesiredService, f Finding, severity string, problems []string) Finding {
	f = f.with(severity, "", append(problems, ProblemOtherServer)...)
	switch {
	case a.w.MeshZone == "":
		f.NoFix = NoFixMeshOff
	case a.hidden[appID(t)]:
		f.NoFix = NoFixMeshHidden
	case t.HostPort == nil || privateBind(t.BindAddress):
		f.NoFix = NoFixNoPublished
	default:
		f.NewScheme, f.NewHost, f.NewPort = f.Scheme, application.DatabaseHost(t.Name, a.w.MeshZone), *t.HostPort
	}
	return f
}

// privateBind reports a published port other servers cannot reach, which includes the default.
func privateBind(value string) bool {
	ip, err := bindaddr.Resolve(value)
	return err != nil || IsLoopback(ip)
}

func (a *analyzer) toTarget(s, t *store.DesiredService, f Finding) (Finding, bool) {
	if t.Name == s.Name {
		return f, false
	}
	f = f.target(t)
	if BrowserKey(f.Key) {
		return a.browser(t, f), true
	}
	if t.Suspended {
		return f.with(SeverityError, NoFixStopped, ProblemTargetStopped), true
	}
	if !a.sameNode(s, t) {
		if a.w.MeshZone != "" && f.Host == application.DatabaseHost(t.Name, a.w.MeshZone) && (t.HostPort == nil || *t.HostPort == f.Port) {
			return f, false
		}
		return a.crossNode(t, f, SeverityError, nil), true
	}
	var problems []string
	names := a.names(s, t)
	knownName := slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, f.Host) }) ||
		(a.w.MeshZone != "" && f.Host == application.DatabaseHost(t.Name, a.w.MeshZone))
	// The app name of a stack is published too, so it is not wrong by itself.
	if !knownName && appID(s) != appID(t) && strings.EqualFold(f.Host, appID(t)) {
		knownName = slices.Contains(privnet.Names([]string{appID(s), appID(t)}, a.w.Apps, a.w.Services).App(appID(t)), appID(t))
	}
	if !knownName {
		problems = append(problems, ProblemUnknownName)
	}
	port := f.Port
	connected := a.isConnected(s, t)
	if t.Port != 0 && !listensOn(t, f.Port) {
		problems = append(problems, ProblemWrongPort)
		// Until the name and the rule are right, no check can tell whether the port is wrong.
		if knownName && connected {
			port, f.NeedsCheck = t.Port, true
		}
	}
	if !connected {
		problems = append(problems, ProblemNotConnected)
	}
	if len(problems) == 0 {
		return f, false
	}
	f = f.with(SeverityError, "", problems...)
	switch {
	case knownName:
		f.NewScheme, f.NewHost, f.NewPort = f.Scheme, f.Host, port
	case len(names) > 0:
		f.NewScheme, f.NewHost, f.NewPort = f.Scheme, names[0], port
	default:
		f.NoFix = NoFixNoName
		return f, true
	}
	return a.needRule(f, connected), true
}

// Rewrite applies the findings of one variable to its value. It reports false
// when the value no longer holds an address a finding was read from.
func Rewrite(value string, findings []Finding) (string, bool) {
	type edit struct {
		ref Ref
		f   Finding
	}
	var edits []edit
	for _, f := range findings {
		if !f.ChangesValue() {
			continue
		}
		for _, ref := range f.spans {
			edits = append(edits, edit{ref, f})
		}
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].ref.Start > edits[j].ref.Start })
	for _, e := range edits {
		if e.ref.End > len(value) {
			return "", false
		}
		if cur, ok := parseAuthority(value[e.ref.Start:e.ref.End]); !ok || cur.Host != e.f.Host {
			return "", false
		}
		host := e.f.NewHost
		if e.f.NewPort != 0 && (e.ref.Explicit || e.f.NewPort != e.ref.Port) {
			host = net.JoinHostPort(host, strconv.Itoa(e.f.NewPort))
		}
		start := e.ref.Start
		if e.f.NewScheme != e.f.Scheme {
			start -= len(e.f.Scheme + "://")
			// A user name between scheme and host would be lost.
			if start < 0 || !strings.EqualFold(value[start:e.ref.Start], e.f.Scheme+"://") {
				return "", false
			}
			host = e.f.NewScheme + "://" + host
		}
		value = value[:start] + host + value[e.ref.End:]
	}
	return value, true
}
