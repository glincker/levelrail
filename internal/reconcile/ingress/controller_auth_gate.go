package ingress

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// AuthGateStore is optional on ServiceStore: a store without it (most test
// fakes) routes every domain without an auth gate.
type AuthGateStore interface {
	ListDomainAuthGates(ctx context.Context) ([]store.DomainAuthGate, error)
}

// applyAuthGates attaches each enabled domain's auth gate to its route. A
// gate that no longer validates leaves its host unrouted: fail closed.
func (c *Controller) applyAuthGates(ctx context.Context, routes []ingress.ProxyRoute, login loginHosts) ([]ingress.ProxyRoute, error) {
	gates, err := c.routeGates(ctx, login)
	if err != nil {
		return routes, err
	}
	if len(gates) == 0 {
		return routes, nil
	}
	return attachAuthGates(routes, gates), nil
}

// LoginGateStore is optional on ServiceStore: app level login gates.
type LoginGateStore interface {
	ListLoginGatedApps(ctx context.Context) (map[string]store.AppLoginGate, error)
}

// loginHosts is the hosts apps with a login gate claimed this pass: true gets
// the built-in sign-in, false (a fallback host) is left unrouted.
type loginHosts map[string]bool

func (c *Controller) loginGatedApps(ctx context.Context) (map[string]store.AppLoginGate, error) {
	ls, ok := c.store.(LoginGateStore)
	if !ok {
		return nil, nil
	}
	return ls.ListLoginGatedApps(ctx)
}

func loginGatedHosts(gated map[string]store.AppLoginGate, services []store.DesiredService, sets map[string]map[string][]string, claimed map[string]string) loginHosts {
	if len(gated) == 0 {
		return nil
	}
	configured := map[string]bool{}
	for _, svc := range services {
		if _, ok := gated[svc.Name]; !ok {
			continue
		}
		for _, h := range routedDomains(svc, sets) {
			configured[svc.Name+" "+h] = true
		}
	}
	out := loginHosts{}
	for host, owner := range claimed {
		if _, ok := gated[owner]; ok {
			out[host] = configured[owner+" "+host]
		}
	}
	return out
}

func (c *Controller) routeGates(ctx context.Context, login loginHosts) (map[string]*ingress.AuthGate, error) {
	var rows []store.DomainAuthGate
	if gs, ok := c.store.(AuthGateStore); ok {
		var err error
		if rows, err = gs.ListDomainAuthGates(ctx); err != nil {
			return nil, err
		}
	}
	b := builtinGate{dial: c.dashboardDial, secret: c.gateSecret}
	gates := authGatesByDomain(ctx, c.logger, rows, os.Getenv, b)
	addLoginGates(ctx, c.logger, gates, login, os.Getenv, b)
	return gates, nil
}

// addLoginGates synthesizes a built-in gate for each login gated host without
// an enabled row of its own.
func addLoginGates(ctx context.Context, logger *slog.Logger, gates map[string]*ingress.AuthGate, login loginHosts, getenv func(string) string, b builtinGate) {
	var rows []store.DomainAuthGate
	for host, configured := range login {
		if _, explicit := gates[host]; explicit {
			continue
		}
		if !configured {
			gates[host] = nil
			continue
		}
		rows = append(rows, store.DomainAuthGate{Domain: host, Enabled: true, Provider: store.GateProviderBuiltin})
	}
	for host, g := range authGatesByDomain(ctx, logger, rows, getenv, b) {
		gates[host] = g
	}
}

func (c *Controller) explicitAuthGate(ctx context.Context, host string) (store.DomainAuthGate, bool, error) {
	gs, ok := c.store.(AuthGateStore)
	if !ok {
		return store.DomainAuthGate{}, false, nil
	}
	rows, err := gs.ListDomainAuthGates(ctx)
	if err != nil {
		return store.DomainAuthGate{}, false, err
	}
	for _, r := range rows {
		if r.Domain == host {
			return r, true, nil
		}
	}
	return store.DomainAuthGate{}, false, nil
}

// builtinGate is where built-in provider gates send their check.
type builtinGate struct {
	dial   string
	secret string
}

// Headers the built-in check answers with; always stripped from clients.
var builtinGateIdentityHeaders = []string{"X-User", "X-Email", "X-Name"}

// builtinAuthGate points a built-in provider row at the dashboard's check
// endpoint over loopback, authenticated by the shared secret.
func builtinAuthGate(row store.DomainAuthGate, b builtinGate, timeout time.Duration) *ingress.AuthGate {
	headers := append(append([]string{}, builtinGateIdentityHeaders...), row.CopyHeaders...)
	return &ingress.AuthGate{
		URL:         "http://" + b.dial + "/api/v1/gate",
		CheckPath:   "/check",
		CopyHeaders: headers,
		Timeout:     timeout,
		SetHeaders: map[string]string{
			ingress.GateHeaderSecret: b.secret,
			// With the port, so sign-in returns the browser to the address it used.
			ingress.GateHeaderHost:     "{http.request.hostport}",
			ingress.GateHeaderProto:    "{http.request.scheme}",
			ingress.GateHeaderClientIP: "{http.request.remote.host}",
			// Set even when empty, so a client cannot pick the mode.
			ingress.GateHeaderMode: "",
		},
	}
}

// authGatesByDomain maps every enabled row to its gate; a nil value marks a
// gated domain whose stored config is invalid.
func authGatesByDomain(ctx context.Context, logger *slog.Logger, rows []store.DomainAuthGate, getenv func(string) string, b builtinGate) map[string]*ingress.AuthGate {
	defaultTimeout, err := ingress.CurrentAuthGateTimeout(ctx, getenv)
	if err != nil {
		logger.WarnContext(ctx, "ingress: ignoring invalid auth gate timeout", slog.String("error", err.Error()))
	}
	gates := map[string]*ingress.AuthGate{}
	for _, row := range rows {
		if !row.Enabled {
			continue
		}
		timeout := defaultTimeout
		if row.TimeoutSeconds > 0 {
			timeout = time.Duration(row.TimeoutSeconds) * time.Second
		}
		g := &ingress.AuthGate{URL: row.AuthURL, CheckPath: row.CheckPath, CopyHeaders: row.CopyHeaders, Timeout: timeout}
		if row.Provider == store.GateProviderBuiltin {
			if b.dial == "" || b.secret == "" {
				logger.WarnContext(ctx, "ingress: built-in auth gate has no check endpoint, domain left unrouted", slog.String("domain", row.Domain))
				gates[row.Domain] = nil
				continue
			}
			g = builtinAuthGate(row, b, timeout)
		}
		if err := g.Validate(); err != nil {
			logger.WarnContext(ctx, "ingress: auth gate invalid, domain left unrouted",
				slog.String("domain", row.Domain), slog.String("error", err.Error()))
			gates[row.Domain] = nil
			continue
		}
		gates[row.Domain] = g
	}
	return gates
}

// attachAuthGates gives every gated host its own route so a gate never
// spills onto a sibling host, and drops hosts whose gate is invalid.
func attachAuthGates(routes []ingress.ProxyRoute, gates map[string]*ingress.AuthGate) []ingress.ProxyRoute {
	out := make([]ingress.ProxyRoute, 0, len(routes))
	for _, r := range routes {
		var rest []string
		for _, h := range r.Hosts {
			g, gated := gates[h]
			if !gated {
				rest = append(rest, h)
				continue
			}
			if g == nil {
				continue
			}
			own := r
			own.Hosts = []string{h}
			own.AuthGate = g
			out = append(out, own)
		}
		if len(rest) > 0 {
			r.Hosts = rest
			out = append(out, r)
		}
	}
	return out
}
