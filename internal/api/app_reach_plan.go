package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appreach"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/store"
)

// Step kinds. Each one is a call to a route that already exists, made with the caller's own session.
const (
	reachStepCreateRule = "create_rule"
	reachStepDeleteRule = "delete_rule"
	reachStepSignIn     = "sign_in"
)

// Reasons a preset cannot be applied.
const (
	reachBlockedNoDomain    = "no_domain"
	reachBlockedLocal       = "local_instance"
	reachBlockedProxy       = "proxy_hides_addresses"
	reachBlockedDocker      = "docker_hides_addresses"
	reachBlockedHidden      = "visitors_look_local"
	reachBlockedDashboard   = "dashboard_domain"
	reachBlockedWildcard    = "wildcard_only"
	reachBlockedNoAddress   = "no_addresses"
	reachBlockedLockout     = "self_lockout"
	reachBlockedRuleLimit   = "rule_limit"
	reachBlockedSignIn      = "sign_in_unavailable"
	reachBlockedParentLogin = "sign_in_inherited"
)

// Things to know before applying.
const (
	reachWarnPorts        = "ports_skip_firewall"
	reachWarnWildcard     = "wildcard_not_covered"
	reachWarnEarlierAllow = "earlier_rule_allows"
	reachWarnEarlierBlock = "earlier_rule_blocks"
	reachWarnWebhooks     = "webhooks_blocked"
	reachWarnSignInHooks  = "sign_in_blocks_webhooks"
	reachWarnCaller       = "caller_unknown"
	reachWarnProxy        = "check_proxy_addresses"
	reachWarnIPv6         = "ipv6_looks_public"
	reachWarnDeployURLs   = "deploy_urls_not_covered"
)

type reachPlanRequest struct {
	Preset    appreach.Preset `json:"preset"`
	Addresses []string        `json:"addresses,omitempty"`
	OpenPaths []string        `json:"open_paths,omitempty"`
	// AllowCaller adds the caller's address when the preset would shut it out; on unless set to false.
	AllowCaller *bool `json:"allow_caller,omitempty"`
	// SignIn overrides what the preset does with the sign-in, so an undo restores both halves.
	SignIn *bool `json:"sign_in,omitempty"`
}

type reachStep struct {
	Kind string `json:"kind"`
	// Rule is set for create_rule: POST /api/v1/firewall/edge/rules.
	Rule *edgefw.Rule `json:"rule,omitempty"`
	// RuleID and RuleName are set for delete_rule: DELETE /api/v1/firewall/edge/rules/{id}.
	RuleID   string `json:"rule_id,omitempty"`
	RuleName string `json:"rule_name,omitempty"`
	// SignIn is set for sign_in: PUT /api/v1/apps/{name}/login-gate.
	SignIn *setAppLoginGateRequest `json:"sign_in,omitempty"`
}

type reachPlanResource struct {
	App    string          `json:"app"`
	Preset appreach.Preset `json:"preset"`
	// Blocked says why the preset cannot be applied; Steps is then empty.
	Blocked string `json:"blocked,omitempty"`
	// Unchanged is true when the app already has exactly this setup.
	Unchanged bool          `json:"unchanged"`
	Before    []reachDomain `json:"before"`
	After     []reachDomain `json:"after"`
	Allowed   []string      `json:"allowed"`
	Caller    string        `json:"caller_address,omitempty"`
	// CallerAdded is true when the caller's address was added so they keep access.
	CallerAdded bool        `json:"caller_added"`
	Warnings    []string    `json:"warnings"`
	Ports       []reachPort `json:"ports"`
	Steps       []reachStep `json:"steps"`
	// Undo is the request that brings the present setup back.
	Undo reachPlanRequest `json:"undo"`
}

func undoRequest(cur reachPreset) reachPlanRequest {
	on := cur.SignIn
	return reachPlanRequest{Preset: cur.Preset, Addresses: cur.Addresses, OpenPaths: cur.OpenPaths, SignIn: &on}
}

// dashboardHosts are the hosts a preset must never restrict.
func (rt *Router) dashboardHosts(ctx context.Context) ([]string, error) {
	var out []string
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return nil, err
	}
	out = append(out, strings.ToLower(s.PrimaryDomain))
	base, err := rt.controlPlaneBaseURL(ctx)
	if err != nil && !errors.Is(err, errNoPrimaryDomain) {
		return nil, err
	}
	if u, perr := url.Parse(base); perr == nil {
		out = append(out, strings.ToLower(u.Hostname()))
	}
	return slices.DeleteFunc(out, func(h string) bool { return h == "" }), nil
}

// planReach computes the steps and never writes.
func (rt *Router) planReach(r *http.Request, svc *store.DesiredService, req reachPlanRequest, spec appreach.Spec) (reachPlanResource, error) {
	ctx := r.Context()
	cur, rules, err := rt.appReach(r, svc)
	if err != nil {
		return reachPlanResource{}, err
	}
	plan := reachPlanResource{App: svc.Name, Preset: req.Preset, Before: cur.Domains, After: []reachDomain{}, Allowed: []string{},
		Caller: cur.CallerAddress, Warnings: []string{}, Ports: []reachPort{}, Steps: []reachStep{}, Undo: undoRequest(cur.Current)}
	var hosts, wild []string
	for _, d := range cur.Domains {
		if d.Wildcard {
			wild = append(wild, d.Domain)
			continue
		}
		hosts = append(hosts, d.Domain)
	}
	for _, p := range cur.Ports {
		if p.SkipsFirewall {
			plan.Ports = append(plan.Ports, p)
		}
	}
	signIn := cur.Current.SignIn
	switch {
	case req.SignIn != nil:
		signIn = *req.SignIn
	case req.Preset == appreach.PresetLogin:
		signIn = true
	case req.Preset == appreach.PresetPublic:
		signIn = false
	}
	var containers []netip.Prefix
	if req.Preset.Restricts() {
		if containers, spec.Containers, err = rt.containerNetworks(ctx); err != nil {
			return plan, err
		}
	}
	if plan.Blocked, err = rt.presetBlocked(ctx, svc, req.Preset, hosts, wild, signIn, cur, containers); err != nil {
		return plan, err
	}
	if plan.Blocked != "" {
		return plan, nil
	}
	if req.Preset.Restricts() {
		plan.Blocked = rt.coverCaller(req, &spec, &plan)
		if plan.Blocked != "" {
			return plan, nil
		}
	}
	diff := appreach.Diff(rules, svc.Name, hosts, spec)
	if len(diff.Create) > 0 && len(rules)+len(diff.Create) > rt.edgeFW.engine.Limits().MaxRules {
		plan.Blocked = reachBlockedRuleLimit
		return plan, nil
	}
	rt.reachSteps(&plan, cur, diff, signIn)
	rt.reachAfter(svc, &plan, rules, diff, cur, signIn)
	rt.reachWarnings(ctx, svc, &plan, req.Preset, spec, wild, signIn && !cur.Current.SignIn)
	return plan, nil
}

func (rt *Router) presetBlocked(ctx context.Context, svc *store.DesiredService, preset appreach.Preset, hosts, wild []string, signIn bool, cur appReachResource, containers []netip.Prefix) (string, error) {
	changes := signIn != cur.Current.SignIn
	// A sign-in that is already on still guards nothing without a domain.
	if changes || (signIn && !preset.Restricts()) {
		if rt.gate == nil {
			return reachBlockedSignIn, nil
		}
		g, err := rt.appLoginGateState(ctx, svc)
		if err != nil {
			return "", err
		}
		switch {
		case signIn && len(g.Domains) == 0:
			return reachBlockedNoDomain, nil
		case changes && signIn && !g.BuiltinAvailable:
			return reachBlockedSignIn, nil
		case !signIn && g.InheritedFrom != "":
			return reachBlockedParentLogin, nil
		}
	}
	if !preset.Restricts() {
		return "", nil
	}
	switch {
	case len(hosts) == 0 && len(wild) > 0:
		return reachBlockedWildcard, nil
	case len(hosts) == 0:
		return reachBlockedNoDomain, nil
	case localmode.Enabled(os.Getenv):
		return reachBlockedLocal, nil
	case cur.ClientAddresses == clientAddrsProxy:
		return reachBlockedProxy, nil
	case cur.ClientAddresses == clientAddrsDocker:
		return reachBlockedDocker, nil
	case rt.visitorsHidden(cur.CallerAddress, hosts, containers):
		return reachBlockedHidden, nil
	}
	dash, err := rt.dashboardHosts(ctx)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(hosts, func(h string) bool { return slices.Contains(dash, h) }) {
		return reachBlockedDashboard, nil
	}
	return "", nil
}

// containerNetworks lists the ranges containers on this server use now, and those plus the pool new networks come from.
func (rt *Router) containerNetworks(ctx context.Context) (live, reserved []netip.Prefix, err error) {
	admin, ok := rt.dockerPinger.(docker.NetworkAdmin)
	if !ok {
		usual := []netip.Prefix{dockerBridgeRange}
		return usual, usual, nil
	}
	nets, err := admin.DescribeNetworks(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	for _, n := range nets {
		// A macvlan network shares the subnet of the real local network.
		if n.Driver == "bridge" {
			live = append(live, parseTrustedEntries(n.Subnets)...)
		}
	}
	usage, err := admin.NetworkPoolUsage(ctx)
	if err != nil {
		return nil, nil, err
	}
	return live, append(slices.Clone(live), parseTrustedEntries([]string{usage.Pool})...), nil
}

// visitorsHidden reports whether the caller or a recent visitor has an address of a tunnel or proxy on this
// server, so address rules would judge that proxy and not the people behind it.
func (rt *Router) visitorsHidden(caller string, hosts []string, containers []netip.Prefix) bool {
	onServer := func(ip netip.Addr) bool { return ip.Unmap().IsLoopback() || appreach.Covers(containers, ip) }
	if me, err := netip.ParseAddr(caller); err == nil && onServer(me) {
		return true
	}
	seen := func(host string, match func(netip.Addr) bool) bool {
		return slices.ContainsFunc(rt.edgeFW.engine.Stats.Top(host, edgefw.DimIP, time.Now(), 0), func(row edgefw.TopRow) bool {
			ip, err := netip.ParseAddr(row.Key)
			return err == nil && match(ip)
		})
	}
	// Apps may call each other's domains from containers, so those addresses only count on this app's own hosts.
	return seen("", netip.Addr.IsLoopback) || slices.ContainsFunc(hosts, func(h string) bool { return seen(h, onServer) })
}

// coverCaller keeps the caller inside the allowed set, or says why the preset is refused.
func (rt *Router) coverCaller(req reachPlanRequest, spec *appreach.Spec, plan *reachPlanResource) string {
	me, err := netip.ParseAddr(plan.Caller)
	if err != nil || me.IsUnspecified() {
		plan.Warnings = append(plan.Warnings, reachWarnCaller)
	} else if !appreach.Covers(spec.Allowed(), me) {
		if req.AllowCaller != nil && !*req.AllowCaller {
			return reachBlockedLockout
		}
		me = me.Unmap().WithZone("")
		spec.Addresses = append(spec.Addresses, netip.PrefixFrom(me, me.BitLen()))
		plan.CallerAdded = true
	}
	if len(spec.Allowed()) == 0 {
		return reachBlockedNoAddress
	}
	plan.Allowed = prefixStrings(spec.Allowed())
	return ""
}

// reachSteps orders the calls so the app is never more open in between than before or after.
func (rt *Router) reachSteps(plan *reachPlanResource, cur appReachResource, diff appreach.Changes, signIn bool) {
	gate := reachStep{Kind: reachStepSignIn, SignIn: &setAppLoginGateRequest{Enabled: signIn}}
	if signIn && !cur.Current.SignIn {
		plan.Steps = append(plan.Steps, gate)
	}
	for i := range diff.Create {
		plan.Steps = append(plan.Steps, reachStep{Kind: reachStepCreateRule, Rule: &diff.Create[i]})
	}
	for _, old := range diff.Delete {
		plan.Steps = append(plan.Steps, reachStep{Kind: reachStepDeleteRule, RuleID: old.ID, RuleName: old.Name})
	}
	if !signIn && cur.Current.SignIn {
		plan.Steps = append(plan.Steps, gate)
	}
	plan.Unchanged = len(plan.Steps) == 0
}

func (rt *Router) reachAfter(svc *store.DesiredService, plan *reachPlanResource, rules []edgefw.Rule, diff appreach.Changes, cur appReachResource, signIn bool) {
	next := rules
	if len(diff.Create)+len(diff.Delete) > 0 {
		next = slices.DeleteFunc(slices.Clone(rules), func(r edgefw.Rule) bool { return r.Note == appreach.Note(svc.Name) })
		next = append(next, diff.Create...)
	}
	for _, d := range cur.Domains {
		a := reachDomainView(next, d.Domain)
		a.Automatic, a.SignIn = d.Automatic, signIn && !d.Automatic
		if cur.LocalInstance {
			a.Reach = d.Reach
		}
		plan.After = append(plan.After, a)
	}
}

func (rt *Router) reachWarnings(ctx context.Context, svc *store.DesiredService, plan *reachPlanResource, preset appreach.Preset, spec appreach.Spec, wild []string, signInAdded bool) {
	warn := func(on bool, code string) {
		if on && !slices.Contains(plan.Warnings, code) {
			plan.Warnings = append(plan.Warnings, code)
		}
	}
	tightens := preset != appreach.PresetPublic
	warn(tightens && len(plan.Ports) > 0, reachWarnPorts)
	warn(tightens && len(rt.retainedSiblingRows(ctx, svc.Name)) > 0, reachWarnDeployURLs)
	warn(signInAdded, reachWarnSignInHooks)
	if !preset.Restricts() {
		return
	}
	warn(len(wild) > 0, reachWarnWildcard)
	warn(len(spec.OpenPaths) == 0, reachWarnWebhooks)
	warn(preset == appreach.PresetLocal, reachWarnProxy)
	warn(preset == appreach.PresetLocal, reachWarnIPv6)
	for _, d := range plan.After {
		if d.Wildcard {
			continue
		}
		warn(d.Reach == appreach.ReachInternet || d.OtherAllowed > 0 || d.CustomRules || len(d.OpenPaths) > len(spec.OpenPaths), reachWarnEarlierAllow)
		warn(d.Reach == appreach.ReachNobody, reachWarnEarlierBlock)
	}
}

// reachQueryFlag reads a query flag that may be left out.
func reachQueryFlag(q url.Values, key string) (*bool, error) {
	raw := q.Get(key)
	if raw == "" {
		return nil, nil //nolint:nilnil // absent is a valid answer here
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, fmt.Errorf("%s must be true or false", key)
	}
	return &v, nil
}

func parseReachPlanQuery(q url.Values) (reachPlanRequest, error) {
	req := reachPlanRequest{Preset: appreach.Preset(q.Get("preset")), Addresses: q["address"], OpenPaths: q["open_path"]}
	if !req.Preset.Valid() {
		return req, errors.New("preset must be public, local, addresses or login")
	}
	var err error
	if req.AllowCaller, err = reachQueryFlag(q, "allow_caller"); err != nil {
		return req, err
	}
	req.SignIn, err = reachQueryFlag(q, "sign_in")
	return req, err
}

// handlePlanAppReach handles GET /api/v1/apps/{name}/reach/plan. It returns the calls that apply a preset
// and changes nothing itself, so every write keeps the permission, audit and lockout checks of its own route.
func (rt *Router) handlePlanAppReach(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadExposureApp(w, r)
	if !ok {
		return
	}
	req, err := parseReachPlanQuery(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	spec := appreach.Spec{}
	if req.Preset.Restricts() {
		addrs, err := appreach.ParseAddresses(req.Addresses)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		paths, err := appreach.ParseOpenPaths(req.OpenPaths)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		spec = appreach.Spec{Preset: req.Preset, Addresses: addrs, OpenPaths: paths}
	}
	plan, err := rt.planReach(r, svc, req, spec)
	if err != nil {
		rt.internalError(w, "api: plan app reach failed", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
