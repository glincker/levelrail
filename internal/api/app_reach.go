package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/appreach"
	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/exposure"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/store"
)

// Kinds of published port on the reach card.
const (
	reachPortApp       = "app"
	reachPortPublished = "published"
	reachPortStream    = "stream"
)

type reachDomain struct {
	Domain    string         `json:"domain"`
	Automatic bool           `json:"automatic"`
	Reach     appreach.Reach `json:"reach"`
	// Allowed lists sources from rules for this domain; rules for every domain are only counted.
	Allowed      []string `json:"allowed"`
	OtherAllowed int      `json:"other_allowed,omitempty"`
	OpenPaths    []string `json:"open_paths"`
	// CustomRules is true when a hand written rule lets some requests past the restriction.
	CustomRules bool `json:"custom_rules,omitempty"`
	SignIn      bool `json:"sign_in"`
	// Wildcard domains cannot carry an address preset, because rules name one host.
	Wildcard bool `json:"wildcard,omitempty"`
}

type reachPort struct {
	Port     int            `json:"port"`
	Protocol string         `json:"protocol"`
	Kind     string         `json:"kind"`
	Reach    appreach.Reach `json:"reach"`
	Allowed  []string       `json:"allowed"`
	// SkipsFirewall is true when traffic to this port never passes the web firewall or the sign-in.
	SkipsFirewall bool   `json:"skips_firewall"`
	Reason        string `json:"reason,omitempty"`
}

type reachPreset struct {
	Preset    appreach.Preset `json:"preset"`
	Addresses []string        `json:"addresses"`
	OpenPaths []string        `json:"open_paths"`
	SignIn    bool            `json:"sign_in"`
}

type appReachResource struct {
	App string `json:"app"`
	// Reach is the widest audience of any domain or port.
	Reach   appreach.Reach `json:"reach"`
	Current reachPreset    `json:"current"`
	Domains []reachDomain  `json:"domains"`
	Ports   []reachPort    `json:"ports"`
	// LocalInstance means the dashboard and domains listen on this machine only.
	LocalInstance bool `json:"local_instance"`
	// BehindNAT means no public address is on this server, so a router or cloud must forward traffic to it.
	BehindNAT       bool   `json:"behind_nat"`
	ClientAddresses string `json:"client_addresses"`
	CallerAddress   string `json:"caller_address,omitempty"`
}

var reachRank = map[appreach.Reach]int{
	appreach.ReachNobody: 0, appreach.ReachMachine: 1, appreach.ReachLocal: 2, appreach.ReachAddresses: 3,
	appreach.ReachUnknown: 4, appreach.ReachInternet: 5,
}

func widerReach(a, b appreach.Reach) appreach.Reach {
	if reachRank[b] > reachRank[a] {
		return b
	}
	return a
}

// reachHosts lists every host the ingress serves svc on and whether they are automatic names.
func (rt *Router) reachHosts(ctx context.Context, svc *store.DesiredService) (hosts []string, automatic bool, err error) {
	// The environment's own domain set replaces the app's, so read what is really routed.
	domains := svc.Domains
	if g := rt.gate; g != nil {
		if domains, err = g.AppRoutedDomains(ctx, svc.Name); err != nil {
			return nil, false, err
		}
	}
	for _, d := range domains {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" && !slices.Contains(hosts, d) {
			hosts = append(hosts, d)
		}
	}
	if len(hosts) > 0 {
		return hosts, false, nil
	}
	ing, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return nil, false, err
	}
	if ing.FallbackDomainsDisabled || !ingress.ServesHTTP(*svc) {
		return nil, false, nil
	}
	for _, res := range rt.servedResolvers(ctx) {
		if d, ok := res.Domain(svc.Name); ok && !slices.Contains(hosts, strings.ToLower(d)) {
			hosts = append(hosts, strings.ToLower(d))
		}
	}
	return hosts, true, nil
}

// reachChain reads the Docker rules at most once, and only when a port needs them.
func (rt *Router) reachChain(ctx context.Context) func() exposure.Chain {
	return sync.OnceValue(func() exposure.Chain { return rt.exposure.ReadChain(ctx) })
}

func (rt *Router) reachPorts(ctx context.Context, svc *store.DesiredService, chain func() exposure.Chain) ([]reachPort, error) {
	out := []reachPort{}
	local := rt.isLocalNode(svc.NodeID)
	vm, _ := managedVM()
	add := func(port int, proto, kind, bind string, containerPort int) {
		if port < 1 || port > 65535 {
			return
		}
		ip, err := bindaddr.Resolve(bind)
		if err != nil {
			ip = ""
		}
		p := reachPort{Port: port, Protocol: proto, Kind: kind, Allowed: []string{}}
		switch exposure.Classify([]string{ip}, port, containerPort, proto, exposure.Chain{Readable: true}, "").Class {
		case exposure.ClassLoopback:
			p.Reach = appreach.ReachMachine
		case exposure.ClassPrivate:
			p.Reach = appreach.ReachLocal
		default:
			p.Reach = appreach.ReachInternet
		}
		// Docker rules only filter container ports, streams are answered by the control plane itself.
		if p.Reach == appreach.ReachInternet && local && kind != reachPortStream && rt.exposure != nil && !rt.exposure.Unsupported() {
			v := exposure.Classify([]string{ip}, port, containerPort, proto, chain(), rt.exposure.Prefix())
			switch v.Class {
			case exposure.ClassRestricted:
				p.Reach, p.Allowed = reachOfStrings(v.Allowed), append(p.Allowed, v.Allowed...)
			case exposure.ClassUnknown:
				p.Reach, p.Reason = appreach.ReachUnknown, v.Reason
			}
		}
		// A managed VM forwards only the dashboard and the ingress to its host.
		if vm && reachRank[p.Reach] > reachRank[appreach.ReachMachine] {
			p.Reach = appreach.ReachMachine
		}
		p.SkipsFirewall = p.Reach != appreach.ReachMachine
		out = append(out, p)
	}
	bind := svc.BindAddress
	if svc.HostPort != nil {
		add(*svc.HostPort, "tcp", reachPortApp, bind, svc.Port)
	}
	for _, p := range svc.PublishedPorts {
		add(p.HostPort, p.EffectiveProtocol(), reachPortPublished, p.EffectiveBind(bind), p.ContainerPort)
	}
	streams, err := rt.apps.ListAppStreamsForService(ctx, svc.Name)
	if err != nil {
		return nil, err
	}
	for _, s := range streams {
		add(s.HostPort, "tcp", reachPortStream, bindaddr.Public, s.ContainerPort)
	}
	return out, nil
}

func reachOfStrings(raw []string) appreach.Reach {
	var ps []netip.Prefix
	for _, s := range raw {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil {
				return appreach.ReachUnknown
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		ps = append(ps, p)
	}
	return appreach.ReachOf(ps)
}

func prefixStrings(ps []netip.Prefix) []string {
	out := []string{}
	for _, p := range ps {
		if p.IsSingleIP() {
			out = append(out, p.Addr().String())
			continue
		}
		out = append(out, p.String())
	}
	return out
}

func reachDomainView(rules []edgefw.Rule, host string) reachDomain {
	v := appreach.View(rules, host)
	d := reachDomain{Domain: host, Reach: v.Reach(), Allowed: []string{}, OpenPaths: append([]string{}, v.OpenPaths...),
		OtherAllowed: v.OtherAllowed, CustomRules: v.Custom, Wildcard: strings.Contains(host, "*")}
	if v.Closed {
		// An app viewer may not be allowed to list rules that cover other apps.
		d.Allowed = prefixStrings(v.Own)
	}
	return d
}

// appReach is the card's state plus the rules and hosts a plan needs.
func (rt *Router) appReach(r *http.Request, svc *store.DesiredService) (appReachResource, []edgefw.Rule, error) {
	ctx := r.Context()
	res := appReachResource{App: svc.Name, Reach: appreach.ReachNobody, Domains: []reachDomain{}, LocalInstance: localmode.Enabled(os.Getenv)}
	rules, err := rt.edgeFW.loadRules(ctx)
	if err != nil {
		return res, nil, err
	}
	hosts, automatic, err := rt.reachHosts(ctx, svc)
	if err != nil {
		return res, nil, err
	}
	if res.Ports, err = rt.reachPorts(ctx, svc, rt.reachChain(ctx)); err != nil {
		return res, nil, err
	}
	spec := appreach.Current(rules, svc.Name)
	res.Current = reachPreset{Preset: spec.Preset, Addresses: prefixStrings(spec.Addresses), OpenPaths: append([]string{}, spec.OpenPaths...)}
	if rt.gate != nil {
		g, err := rt.appLoginGateState(ctx, svc)
		if err != nil {
			return res, nil, err
		}
		res.Current.SignIn = g.Enabled
	}
	if res.Current.Preset == "" {
		res.Current.Preset = appreach.PresetPublic
		if res.Current.SignIn {
			res.Current.Preset = appreach.PresetLogin
		}
	}
	for _, h := range hosts {
		d := reachDomainView(rules, h)
		d.Automatic, d.SignIn = automatic, res.Current.SignIn && !automatic
		if res.LocalInstance && reachRank[d.Reach] > reachRank[appreach.ReachMachine] {
			d.Reach = appreach.ReachMachine
		}
		res.Domains = append(res.Domains, d)
		res.Reach = widerReach(res.Reach, d.Reach)
	}
	for _, p := range res.Ports {
		res.Reach = widerReach(res.Reach, p.Reach)
	}
	res.BehindNAT = !res.LocalInstance && !hostHasPublicIPv4()
	res.ClientAddresses = rt.clientAddresses(ctx)
	res.CallerAddress = clientIP(r)
	return res, rules, nil
}

func hostHasPublicIPv4() bool {
	return slices.ContainsFunc(reachableIPv4s(hostInterfaceAddrs()), ingress.IsPubliclyRoutable)
}

// handleGetAppReach handles GET /api/v1/apps/{name}/reach.
func (rt *Router) handleGetAppReach(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadExposureApp(w, r)
	if !ok {
		return
	}
	res, _, err := rt.appReach(r, svc)
	if err != nil {
		rt.internalError(w, "api: app reach failed", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusOK, res)
}
