package ingress

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/reverseproxy"
)

func init() {
	// ref: 546ff26d3d13
	caddy.RegisterModule(stableSwitchModule{})
	caddy.RegisterModule(appUpstreamsModule{})
}

const (
	stableSwitchHandlerName = "levelrail_stable_switch"
	appUpstreamsSourceName  = "levelrail_app"
	// stableDialVar carries the dial the switch chose, so the proxy dials the
	// backend the decision was made on even if the map changes mid request.
	stableDialVar = "levelrail_stable_dial"
)

// StableState is one sleeping-capable app's live routing state.
type StableState struct {
	Asleep bool
	// Dial is the live backend; empty means no backend yet, so requests wake.
	Dial string
}

var stableBackends struct {
	mu   sync.RWMutex
	apps map[string]StableState
}

// PublishStableBackends replaces the live app map the stable routes read.
func PublishStableBackends(apps map[string]StableState) {
	m := make(map[string]StableState, len(apps))
	for k, v := range apps {
		m[k] = v
	}
	stableBackends.mu.Lock()
	stableBackends.apps = m
	stableBackends.mu.Unlock()
}

// MergeStableBackends adds or replaces entries and keeps the rest, so routes
// of the config still live keep their state until the new one is applied.
func MergeStableBackends(apps map[string]StableState) {
	stableBackends.mu.Lock()
	defer stableBackends.mu.Unlock()
	m := make(map[string]StableState, len(stableBackends.apps)+len(apps))
	for k, v := range stableBackends.apps {
		m[k] = v
	}
	for k, v := range apps {
		m[k] = v
	}
	stableBackends.apps = m
}

// StableBackend returns app's live dial; ok is false when the app is missing,
// asleep or has no backend, and the request must take the wake chain.
func StableBackend(app string) (dial string, ok bool) {
	stableBackends.mu.RLock()
	s, found := stableBackends.apps[app]
	stableBackends.mu.RUnlock()
	if !found || s.Asleep || s.Dial == "" {
		return "", false
	}
	return s.Dial, true
}

// StableSwitchHandler is the wire shape of the levelrail_stable_switch handler.
type StableSwitchHandler struct {
	Handler string  `json:"handler"`
	App     string  `json:"app"`
	Proxy   []Route `json:"proxy"`
	Wake    []Route `json:"wake"`
}

// AppUpstreams is the wire shape of the levelrail_app dynamic upstream source.
type AppUpstreams struct {
	Source string `json:"source"`
	App    string `json:"app"`
}

// stableSwitchModule (http.handlers.levelrail_stable_switch) holds an app's
// awake and asleep chains, so a sleep or wake swaps chains without a reload.
type stableSwitchModule struct {
	App   string              `json:"app"`
	Proxy caddyhttp.RouteList `json:"proxy,omitempty"`
	Wake  caddyhttp.RouteList `json:"wake,omitempty"`
}

func (stableSwitchModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers." + stableSwitchHandlerName,
		New: func() caddy.Module { return new(stableSwitchModule) },
	}
}

func (m *stableSwitchModule) Provision(ctx caddy.Context) error {
	if m.App == "" || len(m.Proxy) == 0 || len(m.Wake) == 0 {
		return errors.New("stable switch needs an app, a proxy chain and a wake chain")
	}
	if err := m.Proxy.Provision(ctx); err != nil {
		return fmt.Errorf("stable switch proxy chain: %w", err)
	}
	if err := m.Wake.Provision(ctx); err != nil {
		return fmt.Errorf("stable switch wake chain: %w", err)
	}
	return nil
}

func (m *stableSwitchModule) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	if dial, ok := StableBackend(m.App); ok {
		caddyhttp.SetVar(r.Context(), stableDialVar, dial)
		return m.Proxy.Compile(next).ServeHTTP(w, r)
	}
	return m.Wake.Compile(next).ServeHTTP(w, r)
}

// appUpstreamsModule (http.reverse_proxy.upstreams.levelrail_app) reads the
// app's backend from the live map instead of the loaded config.
type appUpstreamsModule struct {
	App string `json:"app"`
}

func (appUpstreamsModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.reverse_proxy.upstreams." + appUpstreamsSourceName,
		New: func() caddy.Module { return new(appUpstreamsModule) },
	}
}

var errNoStableBackend = errors.New("app has no live backend")

func (m *appUpstreamsModule) GetUpstreams(r *http.Request) ([]*reverseproxy.Upstream, error) {
	dial, _ := caddyhttp.GetVar(r.Context(), stableDialVar).(string)
	if dial == "" {
		var ok bool
		if dial, ok = StableBackend(m.App); !ok {
			return nil, errNoStableBackend
		}
	}
	return []*reverseproxy.Upstream{{Dial: dial}}, nil
}

var (
	_ caddy.Provisioner           = (*stableSwitchModule)(nil)
	_ caddyhttp.MiddlewareHandler = (*stableSwitchModule)(nil)
	_ reverseproxy.UpstreamSource = (*appUpstreamsModule)(nil)
)

// newStableProxyHandler is a reverse proxy whose backend comes from the live map.
func newStableProxyHandler(app string) ReverseProxyHandler {
	return ReverseProxyHandler{
		Handler:          "reverse_proxy",
		DynamicUpstreams: &AppUpstreams{Source: appUpstreamsSourceName, App: app},
	}
}

// stableChain is one half of a stable route: the routes and the hosts built from one input route.
type stableChain struct {
	app   string
	idx   int
	chain []Route
}

// stableRoutes pairs the proxy and wake chains of each stable host.
type stableRoutes struct {
	proxy map[string]stableChain
	wake  map[string]stableChain
	order []string
	n     int
}

func (s *stableRoutes) addProxy(app string, hosts []string, chain []Route) {
	if s.proxy == nil {
		s.proxy = map[string]stableChain{}
	}
	s.n++
	for _, h := range hosts {
		if _, dup := s.proxy[h]; dup {
			continue
		}
		s.proxy[h] = stableChain{app: app, idx: s.n, chain: chain}
		s.order = append(s.order, h)
	}
}

func (s *stableRoutes) addWake(app string, hosts []string, chain []Route) {
	if s.wake == nil {
		s.wake = map[string]stableChain{}
	}
	s.n++
	for _, h := range hosts {
		if _, dup := s.wake[h]; !dup {
			s.wake[h] = stableChain{app: app, idx: s.n, chain: chain}
		}
	}
}

// routes builds one switch route per group of hosts sharing both chains. A
// host missing either chain is left unrouted: fail closed, never half guarded.
func (s *stableRoutes) routes() (out []Route, hosts []string) {
	type key struct{ p, w int }
	at := map[key]int{}
	for _, h := range s.order {
		p := s.proxy[h]
		w, ok := s.wake[h]
		if !ok || w.app != p.app {
			slog.Warn("ingress: stable route host lacks a matching wake chain, leaving it unrouted", slog.String("host", h), slog.String("app", p.app))
			continue
		}
		k := key{p.idx, w.idx}
		if i, seen := at[k]; seen {
			out[i].Match[0].Host = append(out[i].Match[0].Host, h)
		} else {
			at[k] = len(out)
			out = append(out, Route{
				Match:  []Matcher{{Host: []string{h}}},
				Handle: []any{StableSwitchHandler{Handler: stableSwitchHandlerName, App: p.app, Proxy: p.chain, Wake: w.chain}},
			})
		}
		hosts = append(hosts, h)
	}
	for h, w := range s.wake {
		if _, ok := s.proxy[h]; !ok {
			slog.Warn("ingress: stable route host lacks a proxy chain, leaving it unrouted", slog.String("host", h), slog.String("app", w.app))
		}
	}
	return out, hosts
}
