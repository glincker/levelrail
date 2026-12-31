package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/domainmove"
	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/store"
)

// domainMoveStore is what moving apps to a new domain needs from the store; *store.DB satisfies it.
type domainMoveStore interface {
	SaveDomainMove(ctx context.Context, m store.DomainMove) error
	GetDomainMove(ctx context.Context, id string) (store.DomainMove, error)
	ListDomainMoves(ctx context.Context, limit int) ([]store.DomainMove, error)
	SaveDomainMoveValues(ctx context.Context, moveID, app string, before, after []byte, at time.Time) error
	GetDomainMoveValues(ctx context.Context, moveID, app string) (before, after []byte, found bool, err error)
	DeleteDomainMoveValues(ctx context.Context, moveID, app string) error
	PruneDomainMoveValues(ctx context.Context, cutoff time.Time) error
	DomainSettings(ctx context.Context, domain string) (map[string][]map[string]any, error)
	ActiveHubProtectedHosts(ctx context.Context) ([]string, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	ListMailDomains(ctx context.Context) ([]store.MailDomain, error)
	ListServiceEnvironmentDomains(ctx context.Context, name string) (map[string][]string, error)
	GetDomainReach(ctx context.Context, domain string) (store.DomainReach, error)
}

const (
	moveTableBasicAuth = "domain_basic_auth"
	moveTableReach     = "domain_reach"
	moveReachMode      = "override_mode"
	moveCopyCert       = "domain_tls_cert"

	moveKeyPurpose  = "domain-move"
	appReadPattern  = "GET /api/v1/apps/{name}"
	appReadBasePath = "/api/v1/apps/"
)

var errDomainMoveTooLarge = errors.New("too many hosts for one move, name fewer apps")

// moveApp is what planning knows about one app before hosts are decided.
type moveApp struct {
	svc      store.DesiredService
	hosts    []domainmove.Pair
	blockers []string
}

// moveMay reports whether the caller holds ability on app, the same answer a path route gives.
func (rt *Router) moveMay(r *http.Request, ability, app string) (bool, error) {
	// ref: 769d18e4e859
	denied, err := rt.firstDeniedRef(r, ability, []resourceRef{appRef(app)})
	return denied == nil && err == nil, err
}

// moveSees reports whether the caller may read app, with the agent limits a direct read of it meets.
func (rt *Router) moveSees(r *http.Request, app string) (bool, error) {
	ok, err := rt.moveMay(r, AbilityRead, app)
	if err != nil || !ok {
		return false, err
	}
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		return false, fmt.Errorf("resolve caller token: %w", err)
	}
	if rec == nil || rec.AgentName == "" || rt.aiControl == nil {
		return true, nil
	}
	reason, err := rt.agentAccessRefusal(r.Context(), rec, agentRequest{
		Ability: AbilityRead, Method: http.MethodGet, Path: appReadBasePath + app, Pattern: appReadPattern, ResourceKind: "app", ResourceName: app,
	})
	return err == nil && reason == "", err
}

// moveKey keys the hashes of a plan, nil when no master key is loaded.
func (rt *Router) moveKey() []byte {
	d, ok := rt.secrets.(interface{ DeriveKey(string) []byte })
	if !ok {
		return nil
	}
	return d.DeriveKey(moveKeyPurpose)
}

// moveSealer encrypts the values a move writes, nil when they cannot be kept safely.
func (rt *Router) moveSealer() envSnapshotSealer {
	sealer, ok := rt.secrets.(envSnapshotSealer)
	if !ok || len(rt.moveKey()) == 0 {
		return nil
	}
	return sealer
}

// moveFirewallReason is why host may not move: rules that name a host do not follow it to a new one.
func (rt *Router) moveFirewallReason(ctx context.Context, host string) string {
	rules, err := rt.edgeFW.loadRules(ctx)
	if err != nil {
		return domainmove.ReasonFirewallState
	}
	if slices.ContainsFunc(rules, func(rule edgefw.Rule) bool { return ruleNamesHost(rule, host) }) {
		return domainmove.ReasonFirewallRule
	}
	return ""
}

func ruleNamesHost(rule edgefw.Rule, host string) bool {
	if !rule.Enabled {
		return false
	}
	if strings.EqualFold(rule.Scope, host) {
		return true
	}
	return slices.ContainsFunc(rule.Conditions, func(c edgefw.Condition) bool {
		if c.Field != edgefw.FieldHost {
			return false
		}
		// An operator this build does not know may match, so it counts.
		if !slices.Contains(edgefw.FieldOps[c.Field], c.Op) {
			return true
		}
		probe := edgefw.Rule{Enabled: true, Action: edgefw.ActionDeny, Conditions: []edgefw.Condition{c}}
		return edgefw.Blocker([]edgefw.Rule{probe}, []edgefw.Request{{Host: host}}) != nil
	})
}

// moveHeldEnvironment reports an app whose restart would wait for approval, or whose environment cannot be read.
func (rt *Router) moveHeldEnvironment(ctx context.Context, app string) bool {
	_, held, err := rt.protectedEnvironmentOf(ctx, app)
	return held || err != nil
}

// sameProtection compares the settings of two hosts. A pinned reach is an own row only on the new host.
func sameProtection(old, next map[string][]map[string]any, reach string) bool {
	if domainmove.Digest(nil, old) == domainmove.Digest(nil, next) {
		return true
	}
	pinned := next[moveTableReach]
	if reach == "" || len(pinned) != 1 || pinned[0][moveReachMode] != reach {
		return false
	}
	if was := old[moveTableReach]; len(was) > 0 && was[0][moveReachMode] != reach {
		return false
	}
	old, next = maps.Clone(old), maps.Clone(next)
	delete(old, moveTableReach)
	delete(next, moveTableReach)
	return domainmove.Digest(nil, old) == domainmove.Digest(nil, next)
}

// planDomainMove only reads. A read that fails is an error, never "not set".
func (rt *Router) planDomainMove(r *http.Request, st domainMoveStore, req domainmove.PlanRequest) (domainmove.Plan, error) {
	ctx := r.Context()
	plan := domainmove.Plan{From: req.From, To: req.To, Hosts: []domainmove.HostPlan{}, Apps: []domainmove.AppPlan{}, MailDomains: []string{}}
	services, err := st.ListDesiredServices(ctx)
	if err != nil {
		return plan, fmt.Errorf("list apps: %w", err)
	}
	slices.SortFunc(services, func(a, b store.DesiredService) int { return strings.Compare(a.Name, b.Name) })

	var all []domainmove.Pair
	hostsOf := map[string][]domainmove.Pair{}
	for _, svc := range services {
		if len(req.Apps) > 0 && !slices.Contains(req.Apps, svc.Name) {
			continue
		}
		for _, d := range svc.Domains {
			if next, ok := domainmove.MapHost(d, req.From, req.To); ok {
				p := domainmove.Pair{Old: domainmove.Normalize(d), New: next}
				hostsOf[svc.Name] = append(hostsOf[svc.Name], p)
				all = append(all, p)
			}
		}
	}
	if len(all) > rt.moveSettings(ctx).maxHosts {
		return plan, errDomainMoveTooLarge
	}

	var apps []*moveApp
	for _, svc := range services {
		hosts := hostsOf[svc.Name]
		refs := false
		for _, v := range svc.Env {
			if _, replaced, _ := domainmove.Rewrite(v, all); len(replaced) > 0 {
				refs = true
				break
			}
		}
		if len(hosts) == 0 && !refs {
			continue
		}
		visible, err := rt.moveSees(r, svc.Name)
		if err != nil {
			return plan, fmt.Errorf("authorize app: %w", err)
		}
		if !visible {
			plan.Hidden++
			continue
		}
		a := &moveApp{svc: svc, hosts: hosts}
		if a.blockers, err = rt.moveAppBlockers(r, st, a, req, refs); err != nil {
			return plan, fmt.Errorf("check app %q: %w", svc.Name, err)
		}
		apps = append(apps, a)
	}

	protected, err := st.ActiveHubProtectedHosts(ctx)
	if err != nil {
		return plan, fmt.Errorf("list provider access rules: %w", err)
	}
	key := rt.moveKey()
	var movable []domainmove.Pair
	for _, a := range apps {
		for _, p := range a.hosts {
			row, done, err := rt.planMoveHost(r, st, a, p, req, protected, key)
			if err != nil {
				return plan, fmt.Errorf("check host %q: %w", p.Old, err)
			}
			if done {
				movable = append(movable, p)
				continue
			}
			plan.Hosts = append(plan.Hosts, row)
			if len(row.Blockers) == 0 {
				movable = append(movable, p)
			}
		}
	}
	for _, a := range apps {
		if row, ok := moveAppRow(a, movable, key); ok {
			plan.Apps = append(plan.Apps, row)
		}
	}
	mail, err := st.ListMailDomains(ctx)
	if err != nil {
		return plan, fmt.Errorf("list mail domains: %w", err)
	}
	for _, m := range mail {
		if _, ok := domainmove.MapHost(m.Domain, req.From, req.To); ok && rt.callerIsRoot(r) {
			plan.MailDomains = append(plan.MailDomains, m.Domain)
		}
	}
	plan.Hash = domainmove.HashPlan(key, plan)
	return plan, nil
}

// moveAppBlockers is why nothing of this app may be touched.
func (rt *Router) moveAppBlockers(r *http.Request, st domainMoveStore, a *moveApp, req domainmove.PlanRequest, refs bool) ([]string, error) {
	ctx, name := r.Context(), a.svc.Name
	out := []string{}
	for _, ability := range []string{AbilityWrite, AbilityDeploy} {
		ok, err := rt.moveMay(r, ability, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			return append(out, domainmove.ReasonNoRights), nil
		}
	}
	if rt.loadStackOwners(ctx).of("App", "App/"+name) != "" {
		out = append(out, domainmove.ReasonComposeStack)
	}
	if a.svc.Suspended {
		out = append(out, domainmove.ReasonStopped)
	}
	if rt.appLockError(ctx, name) != nil {
		out = append(out, domainmove.ReasonLocked)
	}
	if frozen, _, err := rt.freezeCheck(ctx, name); err != nil || frozen {
		out = append(out, domainmove.ReasonFrozen)
	}
	if rt.moveHeldEnvironment(ctx, name) {
		out = append(out, domainmove.ReasonProtectedEnv)
	}
	pending, err := rt.computePendingChanges(ctx, a.svc)
	if err != nil {
		return nil, fmt.Errorf("pending changes: %w", err)
	}
	if pending.Pending {
		out = append(out, domainmove.ReasonPendingChanges)
	}
	sets, err := st.ListServiceEnvironmentDomains(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("environment domains: %w", err)
	}
	if len(sets[a.svc.EnvironmentID]) > 0 && a.svc.EnvironmentID != "" || slices.ContainsFunc(slices.Collect(maps.Values(sets)), func(hosts []string) bool {
		return slices.ContainsFunc(hosts, func(h string) bool {
			_, from := domainmove.MapHost(h, req.From, req.To)
			_, to := domainmove.MapHost(h, req.To, req.From)
			return from || to
		})
	}) {
		out = append(out, domainmove.ReasonEnvDomains)
	}
	if refs {
		if rt.moveSealer() == nil {
			out = append(out, domainmove.ReasonNoKey)
		}
		events := rt.appEvents()
		if events == nil {
			return append(out, domainmove.ReasonNoReleaseInfo), nil
		}
		applied, err := events.GetAppliedConfig(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("applied config: %w", err)
		}
		if applied == nil {
			out = append(out, domainmove.ReasonNoReleaseInfo)
		}
	}
	return out, nil
}

// planMoveHost describes one host. done reports a host an earlier move already redirected.
func (rt *Router) planMoveHost(r *http.Request, st domainMoveStore, a *moveApp, p domainmove.Pair, req domainmove.PlanRequest, protected []string, key []byte) (row domainmove.HostPlan, done bool, err error) {
	ctx, app := r.Context(), a.svc.Name
	row = domainmove.HostPlan{App: app, Old: p.Old, New: p.New, Copies: []string{}, NotCopied: []string{}, Blockers: slices.Clone(a.blockers)}
	block := func(reason string) { row.Blockers = append(row.Blockers, reason) }
	attached := slices.ContainsFunc(a.svc.Domains, func(d string) bool { return strings.EqualFold(d, p.New) })

	if rt.domainRedirect != nil {
		redirect, found, err := rt.domainRedirect.GetDomainRedirect(ctx, p.Old)
		if err != nil {
			return row, false, fmt.Errorf("redirect: %w", err)
		}
		if found && attached && strings.EqualFold(strings.TrimSuffix(redirect.TargetURL, "/"), "https://"+p.New) {
			return row, true, nil
		}
		if found {
			block(domainmove.ReasonRedirect)
		}
	}
	if strings.HasPrefix(p.Old, "*.") {
		block(domainmove.ReasonWildcard)
	}
	if a.svc.Port == 0 {
		block(domainmove.ReasonNoPort)
	}
	for _, host := range []string{p.Old, p.New} {
		owner, err := rt.platformDomainOwnerStrict(ctx, host)
		if err != nil {
			return row, false, err
		}
		if owner != "" {
			block(domainmove.ReasonControlPlane)
			break
		}
	}
	owner, err := rt.attachDomainOwner(ctx, p.New)
	if err != nil {
		return row, false, fmt.Errorf("new host owner: %w", err)
	}
	// A name this app already serves is attached, not taken.
	if owner != app && (owner != "" || !ownHostLabel(rt.standaloneDomainOwner(ctx, p.New, func(name string) bool { return name == app }), app)) {
		block(domainmove.ReasonNewTaken)
	}
	if slices.ContainsFunc(protected, func(h string) bool { return strings.EqualFold(h, p.Old) }) {
		block(domainmove.ReasonProviderAccess)
	}
	if reason := rt.moveFirewallReason(ctx, p.Old); reason != "" {
		block(reason)
	}

	reach, err := st.GetDomainReach(ctx, p.Old)
	if err != nil {
		return row, false, fmt.Errorf("reach mode: %w", err)
	}
	mode := reach.Override
	if mode == "" {
		mode = reach.Detected
	}
	switch domainreach.Mode(mode) {
	case domainreach.Tunnel:
		block(domainmove.ReasonTunnel)
	case domainreach.Tailnet:
		row.Reach = mode
	}

	settings, err := st.DomainSettings(ctx, p.Old)
	if err != nil {
		return row, false, err
	}
	row.Copies = append(row.Copies, slices.Sorted(maps.Keys(settings))...)
	row.Fingerprint = domainmove.Digest(key, settings)
	if _, ok := rt.domainBasicAuthSecrets.(namespaceCopier); !ok && len(settings[moveTableBasicAuth]) > 0 {
		block(domainmove.ReasonSecretCopy)
	}
	if settingsName(settings, req.From) {
		block(domainmove.ReasonOldInSettings)
	}
	if rt.domainTLSCert != nil {
		if _, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, p.Old); err != nil {
			return row, false, fmt.Errorf("certificate: %w", err)
		} else if found {
			row.NotCopied = append(row.NotCopied, moveCopyCert)
		}
	}
	if attached {
		next, err := st.DomainSettings(ctx, p.New)
		if err != nil {
			return row, false, err
		}
		if !sameProtection(settings, next, row.Reach) {
			block(domainmove.ReasonNewDiffers)
		}
	}
	return row, false, nil
}

// ownHostLabel reads a standaloneDomainOwner answer: free, or served by app itself.
func ownHostLabel(label, app string) bool {
	return label == "" || strings.HasPrefix(label, fmt.Sprintf("app %q", app))
}

// settingsName reports a copied setting that points at the domain being left, which would break once it redirects.
func settingsName(settings map[string][]map[string]any, from string) bool {
	for _, rows := range settings {
		for _, row := range rows {
			for _, v := range row {
				if s, ok := v.(string); ok {
					if _, replaced, _ := domainmove.Rewrite(s, []domainmove.Pair{{Old: from, New: ""}}); len(replaced) > 0 || strings.Contains(strings.ToLower(s), "."+from) {
						return true
					}
				}
			}
		}
	}
	return false
}

// moveAppRow lists the variables of one app that name a movable host.
func moveAppRow(a *moveApp, movable []domainmove.Pair, key []byte) (domainmove.AppPlan, bool) {
	row := domainmove.AppPlan{App: a.svc.Name, Variables: []string{}, Refs: []string{}, Emails: []string{}, Unchecked: []string{}, Blockers: a.blockers}
	old := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(a.svc.Env)) {
		_, replaced, email := domainmove.Rewrite(a.svc.Env[k], movable)
		if email {
			row.Emails = append(row.Emails, k)
		}
		if len(replaced) == 0 {
			continue
		}
		row.Variables = append(row.Variables, k)
		old[k] = a.svc.Env[k]
		for _, h := range replaced {
			if !slices.Contains(row.Refs, h) {
				row.Refs = append(row.Refs, h)
			}
		}
	}
	slices.Sort(row.Refs)
	if len(a.hosts) == 0 && len(row.Variables) == 0 && len(row.Emails) == 0 {
		return row, false
	}
	row.Restart = len(row.Variables) > 0
	// Without a key the app is blocked anyway, and a plain hash would let a reader test guesses.
	if len(key) > 0 {
		row.ValuesHash = domainmove.Digest(key, old)
	}
	row.Unchecked = append(row.Unchecked, store.SecretEnvNames(a.svc.SecretEnv)...)
	row.Unchecked = append(row.Unchecked, slices.Collect(maps.Keys(a.svc.VaultEnv))...)
	slices.Sort(row.Unchecked)
	row.Unchecked = slices.Compact(row.Unchecked)
	return row, true
}

// addMoveDNS fills in where each new host points today and who can create its record.
func (rt *Router) addMoveDNS(r *http.Request, plan *domainmove.Plan) {
	ctx := r.Context()
	server := rt.moveServerIPs(ctx)
	root := rt.callerIsRoot(r)
	for i := range plan.Hosts {
		h := &plan.Hosts[i]
		lctx, cancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
		got, err := rt.lookupHost(lctx, h.New)
		cancel()
		switch {
		case err != nil || len(got) == 0:
			h.DNS = domainmove.DNSMissing
		case hostsOverlap(got, server):
			h.DNS = domainmove.DNSReady
		default:
			h.DNS = domainmove.DNSElsewhere
		}
		if h.DNS == domainmove.DNSReady {
			continue
		}
		h.RecordBy, h.Addresses = domainmove.RecordByOperator, server
		if root {
			if mgr, _, _, err := rt.dnsRecordManager(ctx, h.New); err == nil && mgr != nil {
				h.RecordBy = domainmove.RecordByServer
			}
		}
	}
}

func (rt *Router) moveServerIPs(ctx context.Context) []string {
	var server []string
	if host := rt.advertisedPublicHost(ctx); host != "" {
		lctx, cancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
		server = expectedIPs(lctx, rt.lookupHost, host)
		cancel()
	}
	for _, ip := range rt.detectedPublicIPs(ctx) {
		if !containsString(server, ip) {
			server = append(server, ip)
		}
	}
	return server
}
