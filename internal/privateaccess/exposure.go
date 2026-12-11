package privateaccess

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/spec"
)

// Scope is who can reach one published port or route.
type Scope string

// Scopes.
const (
	ScopePublic   Scope = "public"
	ScopePrivate  Scope = "private"
	ScopeLoopback Scope = "loopback"
)

// Exposure kinds.
const (
	ExposurePort  = "port"
	ExposureRoute = "route"
)

// App is the part of an app this package reads.
type App struct {
	Name        string
	BindAddress string
	HostPort    int
	Ports       []spec.PublishedPort
	Domains     []string
	// Remote is true for an app on another node, which this host cannot rebind.
	Remote bool
}

// Exposure is one published port or route and who it reaches.
type Exposure struct {
	App    string `json:"app"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
	Bind   string `json:"bind,omitempty"`
	Scope  Scope  `json:"scope"`
}

// Classify says who an address reaches. Wildcards and global addresses are public.
func Classify(bind string) Scope {
	// ref: ba0313aaa578
	ip, err := bindaddr.Resolve(bind)
	if err != nil {
		return ScopePublic
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ScopePublic
	}
	switch {
	case a.IsLoopback():
		return ScopeLoopback
	case a.IsUnspecified():
		return ScopePublic
	case a.IsPrivate() || inTailnet(a) || a.IsLinkLocalUnicast():
		return ScopePrivate
	}
	return ScopePublic
}

// portBind is the bind one published port really has: its own private or
// public choice, else the service bind.
func portBind(p spec.PublishedPort, service string) string {
	switch p.Bind {
	case spec.PortBindPrivate:
		return bindaddr.Private
	case spec.PortBindPublic:
		return bindaddr.Public
	}
	return service
}

// Exposures lists every host published port and every domain route of the apps.
func Exposures(apps []App) []Exposure {
	var out []Exposure
	for _, a := range apps {
		if a.HostPort > 0 {
			out = append(out, portExposure(a.Name, a.HostPort, "tcp", a.BindAddress))
		}
		for _, p := range a.Ports {
			proto := p.Protocol
			if proto == "" {
				proto = "tcp"
			}
			out = append(out, portExposure(a.Name, p.HostPort, proto, portBind(p, a.BindAddress)))
		}
		for _, d := range a.Domains {
			out = append(out, Exposure{App: a.Name, Kind: ExposureRoute, Detail: d, Scope: ScopePublic})
		}
	}
	sort.Slice(out, func(i, j int) bool { return exposureKey(out[i]) < exposureKey(out[j]) })
	return out
}

func portExposure(app string, port int, proto, bind string) Exposure {
	resolved, err := bindaddr.Resolve(bind)
	if err != nil {
		resolved = bind
	}
	return Exposure{App: app, Kind: ExposurePort, Detail: strconv.Itoa(port) + "/" + proto, Bind: resolved, Scope: Classify(bind)}
}

func exposureKey(e Exposure) string { return e.App + "|" + e.Kind + "|" + e.Detail }

// compareKey adds the bind, so a move to another public address is a change.
func compareKey(e Exposure) string { return exposureKey(e) + "|" + e.Bind }

// Public keeps only what the internet can reach.
func Public(in []Exposure) []Exposure {
	out := []Exposure{}
	for _, e := range in {
		if e.Scope == ScopePublic {
			out = append(out, e)
		}
	}
	return out
}

// Fingerprint is a stable digest of the public set, so a later check can say
// whether it changed without storing the list.
func Fingerprint(in []Exposure) string {
	h := sha256.New()
	for _, e := range Public(in) {
		h.Write([]byte(exposureKey(e) + "|" + e.Bind + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Diff is what became public or stopped being public between two lists.
type Diff struct {
	Added   []Exposure `json:"added"`
	Removed []Exposure `json:"removed"`
}

// Compare diffs the public parts of two lists.
func Compare(before, after []Exposure) Diff {
	d := Diff{Added: []Exposure{}, Removed: []Exposure{}}
	was := map[string]bool{}
	for _, e := range Public(before) {
		was[compareKey(e)] = true
	}
	now := map[string]bool{}
	for _, e := range Public(after) {
		now[compareKey(e)] = true
		if !was[compareKey(e)] {
			d.Added = append(d.Added, e)
		}
	}
	for _, e := range Public(before) {
		if !now[compareKey(e)] {
			d.Removed = append(d.Removed, e)
		}
	}
	return d
}

// Unchanged is true when nothing new became public.
func (d Diff) Unchanged() bool { return len(d.Added) == 0 }

// Eligible says whether an app's public direct port can move to addr, and why not when it cannot.
// Only a direct main port is moved: a proxied app's loopback port feeds the ingress.
func Eligible(a App, addr string) (bool, string) {
	switch {
	case a.Remote:
		return false, "remote_node"
	case a.HostPort <= 0:
		return false, "not_direct"
	case Classify(a.BindAddress) != ScopePublic:
		return false, "not_public"
	case addr == "":
		return false, "no_address"
	}
	return true, ""
}

// Rebind returns the app with its direct port bound to addr only. Ports that
// were public follow the service bind, ports that were private stay on loopback.
func Rebind(a App, addr string) App {
	out := a
	out.BindAddress = addr
	out.Ports = make([]spec.PublishedPort, len(a.Ports))
	for i, p := range a.Ports {
		if p.Bind == spec.PortBindPublic {
			p.Bind = ""
		}
		out.Ports[i] = p
	}
	return out
}

// AppURL is where an app answers on the private address.
type AppURL struct {
	App string `json:"app"`
	URL string `json:"url"`
}

// AppURLs lists the apps whose direct port answers on addr: bound to it, or to every interface.
func AppURLs(apps []App, addr string) []AppURL {
	out := []AppURL{}
	if addr == "" {
		return out
	}
	for _, a := range apps {
		if a.HostPort <= 0 || a.Remote || !reachableOn(a.BindAddress, addr) {
			continue
		}
		out = append(out, AppURL{App: a.Name, URL: "http://" + net.JoinHostPort(addr, strconv.Itoa(a.HostPort))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].App < out[j].App })
	return out
}

func reachableOn(bind, addr string) bool {
	ip, err := bindaddr.Resolve(bind)
	if err != nil {
		return false
	}
	if p, err := netip.ParseAddr(ip); err == nil && p.IsUnspecified() {
		return true
	}
	return ip == addr
}

// DashboardURL is where the dashboard answers on addr, from the control plane's listen address.
func DashboardURL(listenAddr, addr string) (string, bool) {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil || addr == "" || port == "" {
		return "", false
	}
	if host != "" && host != addr {
		if p, perr := netip.ParseAddr(strings.Trim(host, "[]")); perr != nil || !p.IsUnspecified() {
			return "", false
		}
	}
	return "http://" + net.JoinHostPort(addr, port), true
}
