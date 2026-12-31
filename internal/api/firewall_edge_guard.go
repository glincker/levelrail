package api

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// dashboardLockoutError refuses a change after which the caller could no
// longer open the control plane. It cannot be forced.
type dashboardLockoutError struct{ rule string }

func (e *dashboardLockoutError) Error() string {
	return fmt.Sprintf("the rule %q would deny your own access to this dashboard; limit it to an app or a host, or always allow your address first", e.rule)
}

// dashboardProbes are the requests an administrator needs to undo a rule.
var dashboardProbes = []struct{ method, path string }{
	{http.MethodGet, "/"}, {http.MethodGet, "/firewall"}, {http.MethodGet, "/login"},
	{http.MethodPost, "/api/v1/auth/login"}, {http.MethodGet, "/api/v1/auth/session"},
	{http.MethodGet, "/api/v1/firewall/edge/rules"}, {http.MethodPost, "/api/v1/firewall/edge/rules"},
	{http.MethodPut, "/api/v1/firewall/edge/rules/fwr_probe"}, {http.MethodDelete, "/api/v1/firewall/edge/rules/fwr_probe"},
}

func bareHost(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(h)
}

// checkDashboardLockout compares the rules before and after a change, so a
// lockout that already exists never blocks the change that repairs it.
func (rt *Router) checkDashboardLockout(r *http.Request, before, after []edgefw.Rule) error {
	hosts := rt.edgeFW.engine.DashboardHosts()
	if h := bareHost(r.Host); requestFromIngress(r) && h != "" && !slices.Contains(hosts, h) {
		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return nil
	}
	ip, _ := netip.ParseAddr(clientIP(r))
	country, _ := ingress.DefaultGeoResolver().Country(ip, "", false)
	probes := make([]edgefw.Request, 0, len(hosts)*len(dashboardProbes))
	for _, h := range hosts {
		for _, p := range dashboardProbes {
			probes = append(probes, edgefw.Request{Method: p.method, Host: h, Path: p.path, UserAgent: r.UserAgent(), Header: r.Header, IP: ip.Unmap(), Country: country})
		}
	}
	bad := edgefw.Blocker(after, probes)
	if bad == nil || edgefw.Blocker(before, probes) != nil {
		return nil
	}
	return &dashboardLockoutError{rule: bad.Name}
}

// withRuleAdded is the rule list as createFirewallRule will store it.
func withRuleAdded(rules []edgefw.Rule, rule edgefw.Rule, front bool) []edgefw.Rule {
	at := len(rules)
	if front {
		at = insertIndex(rules, rule.Action)
	}
	out := slices.Insert(slices.Clone(rules), at, rule)
	for i := range out {
		out[i].Position = i + 1
	}
	return out
}

// checkRuleChange loads the rules and refuses a change that locks the caller out.
func (rt *Router) checkRuleChange(r *http.Request, change func([]edgefw.Rule) []edgefw.Rule) error {
	before, err := rt.edgeFW.loadRules(r.Context())
	if err != nil {
		return err
	}
	return rt.checkDashboardLockout(r, before, change(slices.Clone(before)))
}

// checkAppScope refuses an app scope nothing serves, which would never match.
func (rt *Router) checkAppScope(ctx context.Context, rule edgefw.Rule) error {
	app, ok := edgefw.AppScope(rule.Scope)
	if !ok {
		return nil
	}
	if err := rt.RefreshEdgeFirewallHosts(ctx); err != nil {
		return err
	}
	if rt.edgeFW.engine.HasApp(app) {
		return nil
	}
	return &edgefw.ValidationError{Fields: []edgefw.FieldError{{Field: "scope", Message: "no app named " + app + " has a domain"}}}
}

// RefreshEdgeFirewallHosts tells the running engine which hosts belong to
// which app and which ones serve the dashboard.
func (rt *Router) RefreshEdgeFirewallHosts(ctx context.Context) error {
	byApp, err := rt.edgeFW.store.ListEdgeFirewallAppHosts(ctx)
	if err != nil {
		return fmt.Errorf("api: list firewall app hosts: %w", err)
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return fmt.Errorf("api: load firewall dashboard host: %w", err)
	}
	saved, err := rt.ingressSettings.GetDashboardURL(ctx)
	if err != nil {
		return fmt.Errorf("api: load firewall dashboard url: %w", err)
	}
	previous, err := rt.ingressSettings.PreviousDashboardHosts(ctx)
	if err != nil {
		return fmt.Errorf("api: load firewall previous dashboard hosts: %w", err)
	}
	hosts := append([]string{settings.PrimaryDomain}, previous...)
	if u, err := url.Parse(saved); err == nil {
		hosts = append(hosts, u.Hostname())
	}
	rt.edgeFW.engine.SetAppHosts(byApp)
	rt.edgeFW.engine.SetDashboardHosts(hosts)
	return nil
}

// WatchEdgeFirewallHosts keeps app scopes current as domains change, until ctx ends.
func (rt *Router) WatchEdgeFirewallHosts(ctx context.Context) {
	every := rt.edgeFW.engine.Limits().HostRefresh
	footprint.After(ctx, every, every, func(ctx context.Context) {
		if err := rt.RefreshEdgeFirewallHosts(ctx); err != nil && ctx.Err() == nil {
			rt.logger.Warn("firewall app hosts not refreshed", slog.String("error", err.Error()))
		}
	})
}

// limitedCallerRefused answers a caller limited to some apps: these views mix
// the visitors of every app on the instance.
func (rt *Router) limitedCallerRefused(w http.ResponseWriter, r *http.Request) bool {
	_, limited, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: firewall visibility failed", err)
		return true
	}
	if limited {
		writeError(w, http.StatusForbidden, "this shows visitors of every app; your access is limited to some of them")
	}
	return limited
}

// keepDashboardOpen lets the address behind a successful firewall change keep
// reaching the dashboard. Only a browser session counts (a CI runner's address
// is shared), from an address the ingress itself saw, and never loopback,
// which a local proxy may share between all visitors.
func (rt *Router) keepDashboardOpen(r *http.Request) {
	ip, err := netip.ParseAddr(clientIP(r))
	if err != nil || !requestFromIngress(r) || ip.Unmap().IsLoopback() {
		return
	}
	if kind, _, _, err := rt.callerPrincipal(r); err != nil || kind != store.PrincipalTypeUser {
		return
	}
	rt.edgeFW.engine.GrantAdmin(ip, time.Now())
}

// handlePreviewFirewallEdgeRule handles POST /api/v1/firewall/edge/rules/preview.
func (rt *Router) handlePreviewFirewallEdgeRule(w http.ResponseWriter, r *http.Request) {
	if rt.limitedCallerRefused(w, r) {
		return
	}
	rule, ok := rt.decodeFirewallRule(w, r)
	if !ok {
		return
	}
	if err := rt.checkAppScope(r.Context(), rule); err != nil {
		rt.firewallWriteFailed(w, "api: preview firewall rule failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.edgeFW.engine.Preview(rule))
}

// firewallWriteFailed answers a refused change with its reason and anything else with a 500.
func (rt *Router) firewallWriteFailed(w http.ResponseWriter, what string, err error) {
	if !writeFirewallValidation(w, err) {
		rt.internalError(w, what, err)
	}
}

// addRefused answers a new rule that would shut the caller out; the caller holds the lock.
func (rt *Router) addRefused(w http.ResponseWriter, r *http.Request, rule edgefw.Rule, front bool) bool {
	err := rt.checkAppScope(r.Context(), rule)
	if err == nil {
		err = rt.checkRuleChange(r, func(rules []edgefw.Rule) []edgefw.Rule { return withRuleAdded(rules, rule, front) })
	}
	if err != nil {
		rt.firewallWriteFailed(w, "api: check firewall rule failed", err)
		return true
	}
	return rt.lockoutRefused(w, r, rule)
}

func (rt *Router) updateRefused(w http.ResponseWriter, r *http.Request, rule edgefw.Rule) bool {
	scopeChanged := false
	err := rt.checkRuleChange(r, func(rules []edgefw.Rule) []edgefw.Rule {
		for i := range rules {
			if rules[i].ID == rule.ID {
				scopeChanged = rules[i].Scope != rule.Scope
				next := rule
				next.Position = rules[i].Position
				rules[i] = next
			}
		}
		return rules
	})
	if err == nil && scopeChanged {
		err = rt.checkAppScope(r.Context(), rule)
	}
	if err != nil {
		rt.firewallWriteFailed(w, "api: check firewall rule failed", err)
		return true
	}
	return rt.lockoutRefused(w, r, rule)
}
