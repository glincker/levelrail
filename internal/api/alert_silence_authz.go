package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/store"
)

// hiddenCountHeader carries how many entries a filtered list left out for this caller.
const hiddenCountHeader = "X-Hidden-Count"

const (
	muteNeedsRootMsg  = "this mutes more than the apps you can change, so it needs the root ability; name the apps or rules to mute instead"
	muteNeedsWriteMsg = "you can only mute alerts of apps you can change"
)

// muteAuthority answers what one caller may mute: every app the entry can reach must be one they
// can write to, and an entry that cannot be tied to named apps needs root.
type muteAuthority struct {
	rt   *Router
	r    *http.Request
	root bool
	// names maps a lowercase app name to its real names, since matchers ignore case.
	names  map[string][]string
	writes map[string]bool
	rules  map[string]*alerting.Rule
	// owners maps a domain to its apps, loaded on first use.
	owners map[string][]string
	// agent is the caller's agent token, nil for people and plain tokens.
	agent *store.APIToken
	// readable answers database reads, built on first use.
	readable func(resourceRef) (bool, error)
}

func (rt *Router) newMuteAuthority(r *http.Request) (*muteAuthority, error) {
	// ref: 3901c911f81c
	members, err := rt.serviceMembership(r.Context())
	if err != nil {
		return nil, fmt.Errorf("api: mute authority: list apps: %w", err)
	}
	agent, err := rt.requestAgent(r)
	if err != nil {
		return nil, fmt.Errorf("api: mute authority: %w", err)
	}
	// An agent is held to named apps, so each one passes the agent limits below.
	m := &muteAuthority{rt: rt, r: r, agent: agent, root: agent == nil && rt.callerIsRoot(r), names: make(map[string][]string, len(members)),
		writes: map[string]bool{}, rules: map[string]*alerting.Rule{}}
	for _, s := range members {
		key := strings.ToLower(s.Name)
		m.names[key] = append(m.names[key], s.Name)
	}
	return m, nil
}

// requestAgent is the agent token behind this request or its session link, nil when there is none.
func (rt *Router) requestAgent(r *http.Request) (*store.APIToken, error) {
	if agentNameFrom(r.Context()) == "" {
		return nil, nil
	}
	if pinned, found, _ := rt.pinnedSessionFor(r); found {
		rec, err := rt.tokens.GetAPITokenByID(r.Context(), pinned.userID)
		if err == nil {
			err = rt.bindAgent(r.Context(), rec)
		}
		if err != nil {
			return nil, fmt.Errorf("resolve agent of session link: %w", err)
		}
		return rec, nil
	}
	raw, _ := bearerToken(r)
	rec, err := rt.lookupBearerToken(r.Context(), raw)
	if err != nil {
		return nil, fmt.Errorf("resolve agent: %w", err)
	}
	return rec, nil
}

// agentAppRefusal applies the agent limits to one app, since routes here name no app in their path. A nil agent has none.
func (rt *Router) agentAppRefusal(ctx context.Context, agent *store.APIToken, app string) (string, error) {
	if agent == nil || rt.aiControl == nil {
		return "", nil
	}
	return rt.agentAccessRefusal(ctx, agent, agentRequest{
		Ability: AbilityWrite, Method: http.MethodPost, Path: "/api/v1/apps/" + app + "/alerts",
		Pattern: "POST /api/v1/apps/{name}/alerts", ResourceKind: "app", ResourceName: app,
	})
}

// resolveApps turns requested names into real ones. It is false when any name is unknown. A stored entry
// may still name deleted apps: those mute nothing, so the ones that are left decide.
func (m *muteAuthority) resolveApps(requested []string, stored bool) ([]string, bool) {
	var out []string
	for _, name := range requested {
		found := m.names[strings.ToLower(name)]
		if len(found) == 0 {
			if stored {
				continue
			}
			return nil, false
		}
		out = append(out, found...)
	}
	return out, len(out) > 0
}

// rule loads one rule, nil when it does not exist.
func (m *muteAuthority) rule(ctx context.Context, id string) (*alerting.Rule, error) {
	if rule, ok := m.rules[id]; ok {
		return rule, nil
	}
	if m.rt.alertRules == nil {
		return nil, nil
	}
	rule, err := m.rt.alertRules.GetRule(ctx, id)
	if errors.Is(err, alerting.ErrRuleNotFound) {
		rule, err = nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("api: mute authority: load rule: %w", err)
	}
	m.rules[id] = rule
	return rule, nil
}

// databaseHidden reports whether rule watches a database the caller may not read.
func (m *muteAuthority) databaseHidden(rule *alerting.Rule) (bool, error) {
	if rule == nil {
		return false, nil
	}
	db, ok := strings.CutPrefix(rule.ResourceID, dbauthz.ResourcePrefix)
	if !ok {
		return false, nil
	}
	if m.readable == nil {
		readable, err := m.rt.authorizeRefPredicate(m.r, AbilityRead)
		if err != nil {
			return false, fmt.Errorf("api: mute authority: database access: %w", err)
		}
		m.readable = readable
	}
	ok, err := m.readable(databaseRef(db))
	if err != nil {
		return false, fmt.Errorf("api: mute authority: database access: %w", err)
	}
	return !ok, nil
}

// ruleApps names the apps a rule belongs to, none for a rule that watches more than one app.
func (m *muteAuthority) ruleApps(ctx context.Context, rule *alerting.Rule) ([]string, error) {
	if rule == nil || alerting.WatchesWholeServer(*rule) {
		return nil, nil
	}
	if app, ok := strings.CutPrefix(rule.ResourceID, "service:"); ok {
		return m.names[strings.ToLower(app)], nil
	}
	if databaseScopedRule(rule.OwnerApp, *rule) {
		if hidden, err := m.databaseHidden(rule); err != nil || hidden {
			return nil, err
		}
		return m.names[strings.ToLower(rule.OwnerApp)], nil
	}
	host, ok := strings.CutPrefix(rule.ResourceID, domainScopePrefix)
	if !ok {
		return nil, nil
	}
	if m.owners == nil {
		owners, err := m.rt.domainOwners(ctx)
		if err != nil {
			return nil, fmt.Errorf("api: mute authority: domain owners: %w", err)
		}
		m.owners = owners
	}
	return m.owners[strings.ToLower(host)], nil
}

// matcherApps names every app a silence can reach, or is false when that is not a fixed set of
// apps. Fields narrow each other, so named apps or named rules alone bound the rest.
func (m *muteAuthority) matcherApps(ctx context.Context, sm alerting.SilenceMatcher, stored bool) ([]string, bool, error) {
	if len(sm.Apps) > 0 {
		apps, ok := m.resolveApps(sm.Apps, stored)
		return apps, ok, nil
	}
	if len(sm.RuleIDs) == 0 {
		return nil, false, nil
	}
	var out []string
	for _, id := range sm.RuleIDs {
		rule, err := m.rule(ctx, id)
		if err != nil {
			return nil, false, err
		}
		apps, err := m.ruleApps(ctx, rule)
		if err != nil {
			return nil, false, err
		}
		if len(apps) == 0 {
			if stored && m.ruleTargetGone(rule) {
				continue
			}
			return nil, false, nil
		}
		out = append(out, apps...)
	}
	return out, len(out) > 0, nil
}

// ruleTargetGone reports whether a rule can no longer fire, because it or its app was deleted.
func (m *muteAuthority) ruleTargetGone(rule *alerting.Rule) bool {
	if rule == nil {
		return true
	}
	app, ok := strings.CutPrefix(rule.ResourceID, "service:")
	if databaseScopedRule(rule.OwnerApp, *rule) {
		app, ok = rule.OwnerApp, true
	}
	return ok && !alerting.WatchesWholeServer(*rule) && len(m.names[strings.ToLower(app)]) == 0
}

func (m *muteAuthority) windowApps(w alerting.MaintenanceWindow, stored bool) ([]string, bool) {
	if w.Scope != alerting.ScopeApp {
		return nil, false
	}
	return m.resolveApps(w.Targets, stored)
}

// refusal says why the caller may not mute these apps, empty when they may.
func (m *muteAuthority) refusal(apps []string, bounded, named bool) (string, error) {
	if m.root {
		return "", nil
	}
	if !bounded || len(apps) == 0 {
		// An unknown name answers like one the caller may not change, so names cannot be probed.
		if named {
			return muteNeedsWriteMsg, nil
		}
		return muteNeedsRootMsg, nil
	}
	for _, app := range apps {
		ok, seen := m.writes[app]
		if !seen {
			denied, err := m.rt.firstDeniedRef(m.r, AbilityWrite, []resourceRef{appRef(app)})
			if err != nil {
				return "", fmt.Errorf("api: mute authority: %w", err)
			}
			ok = denied == nil
			if ok {
				why, err := m.rt.agentAppRefusal(m.r.Context(), m.agent, app)
				if err != nil {
					return "", fmt.Errorf("api: mute authority: %w", err)
				}
				ok = why == ""
			}
			m.writes[app] = ok
		}
		if !ok {
			return muteNeedsWriteMsg, nil
		}
	}
	return "", nil
}

func (m *muteAuthority) silenceRefusal(ctx context.Context, sm alerting.SilenceMatcher, stored bool) (string, error) {
	apps, bounded, err := m.matcherApps(ctx, sm, stored)
	if err != nil {
		return "", err
	}
	return m.refusal(apps, bounded, len(sm.Apps) > 0)
}

func (m *muteAuthority) windowRefusal(w alerting.MaintenanceWindow, stored bool) (string, error) {
	apps, bounded := m.windowApps(w, stored)
	return m.refusal(apps, bounded, w.Scope == alerting.ScopeApp)
}

// muteReader decides which silences and windows a caller sees. A caller limited to some apps sees
// an entry only when it names apps they can read.
type muteReader struct {
	*muteAuthority
	canRead  func(string) bool
	filtered bool
}

func (rt *Router) newMuteReader(r *http.Request) (*muteReader, error) {
	auth, err := rt.newMuteAuthority(r)
	if err != nil {
		return nil, err
	}
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		return nil, fmt.Errorf("api: mute reader: %w", err)
	}
	return &muteReader{muteAuthority: auth, canRead: canRead, filtered: filtered && !auth.root}, nil
}

func (m *muteReader) sees(apps []string, bounded bool) bool {
	if !m.filtered {
		return true
	}
	if !bounded || len(apps) == 0 {
		return false
	}
	for _, app := range apps {
		if !m.canRead(app) {
			return false
		}
	}
	return true
}

// silence reports whether the caller sees s, whether it reaches past named apps and rules, and whether they may change it.
func (m *muteReader) silence(ctx context.Context, s alerting.Silence) (visible, broad, change bool, err error) {
	apps, bounded, err := m.matcherApps(ctx, s.Matchers, true)
	if err != nil {
		return false, false, false, err
	}
	why, err := m.refusal(apps, bounded, false)
	return m.sees(apps, bounded), len(s.Matchers.Apps) == 0 && len(s.Matchers.RuleIDs) == 0, why == "", err
}

func (m *muteReader) window(w alerting.MaintenanceWindow) (visible, broad, change bool, err error) {
	apps, bounded := m.windowApps(w, true)
	why, err := m.refusal(apps, bounded, false)
	return m.sees(apps, bounded), w.Scope != alerting.ScopeApp, why == "", err
}

// mayMute answers the request itself when the caller may not mute what sm matches.
func (rt *Router) mayMute(w http.ResponseWriter, r *http.Request, sm alerting.SilenceMatcher) bool {
	auth, err := rt.newMuteAuthority(r)
	var why string
	if err == nil {
		why, err = auth.silenceRefusal(r.Context(), sm, false)
	}
	return rt.muteAllowed(w, why, err)
}

func (rt *Router) mayMuteWindow(w http.ResponseWriter, r *http.Request, mw alerting.MaintenanceWindow) bool {
	auth, err := rt.newMuteAuthority(r)
	var why string
	if err == nil {
		why, err = auth.windowRefusal(mw, false)
	}
	return rt.muteAllowed(w, why, err)
}

func (rt *Router) muteAllowed(w http.ResponseWriter, why string, err error) bool {
	if err != nil {
		rt.internalError(w, "api: check who may mute", err)
		return false
	}
	if why != "" {
		writeError(w, http.StatusForbidden, why)
		return false
	}
	return true
}

// mayChangeSilence is mayMute for a stored silence. One the caller cannot see answers not found.
func (rt *Router) mayChangeSilence(w http.ResponseWriter, r *http.Request, s alerting.Silence) bool {
	reader, err := rt.newMuteReader(r)
	if err != nil {
		return rt.muteAllowed(w, "", err)
	}
	visible, _, _, err := reader.silence(r.Context(), s)
	if err == nil && !visible {
		writeError(w, http.StatusNotFound, "silence not found")
		return false
	}
	var why string
	if err == nil {
		why, err = reader.silenceRefusal(r.Context(), s.Matchers, true)
	}
	return rt.muteAllowed(w, why, err)
}

// mayChangeWindow is mayMuteWindow for a stored window. One the caller cannot see answers not found.
func (rt *Router) mayChangeWindow(w http.ResponseWriter, r *http.Request, mw alerting.MaintenanceWindow) bool {
	reader, err := rt.newMuteReader(r)
	if err != nil {
		return rt.muteAllowed(w, "", err)
	}
	visible, _, _, err := reader.window(mw)
	if err == nil && !visible {
		writeError(w, http.StatusNotFound, "maintenance window not found")
		return false
	}
	var why string
	if err == nil {
		why, err = reader.windowRefusal(mw, true)
	}
	return rt.muteAllowed(w, why, err)
}

func setHiddenCount(w http.ResponseWriter, n int) {
	if n > 0 {
		w.Header().Set(hiddenCountHeader, strconv.Itoa(n))
	}
}

type mutePreviewResource struct {
	// Rules counts the rules this caller can read that the matcher reaches.
	Rules int `json:"rules"`
	// NeedsRoot means the matcher reaches further than named apps.
	NeedsRoot bool   `json:"needs_root"`
	Allowed   bool   `json:"allowed"`
	Reason    string `json:"reason,omitempty"`
}

// handlePreviewAlertSilence says what a silence would cover, without saving anything.
func (rt *Router) handlePreviewAlertSilence(w http.ResponseWriter, r *http.Request) {
	if !rt.alertNoiseReady(w) {
		return
	}
	q := r.URL.Query()
	sm := alerting.SilenceMatcher{RuleIDs: q["rule"], Apps: q["app"], Nodes: q["node"], Kinds: q["kind"], Severities: q["severity"], Metrics: q["metric"]}
	if err := sm.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	reader, err := rt.newMuteReader(r)
	if err != nil {
		rt.internalError(w, "api: preview silence: caller", err)
		return
	}
	why, err := reader.silenceRefusal(r.Context(), sm, false)
	if err != nil {
		rt.internalError(w, "api: preview silence: access", err)
		return
	}
	res := mutePreviewResource{NeedsRoot: why == muteNeedsRootMsg, Allowed: why == "", Reason: why}
	if res.Rules, err = rt.countMutedRules(r.Context(), reader, sm); err != nil {
		rt.internalError(w, "api: preview silence: rules", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// countMutedRules counts enabled rules sm would mute, among those the caller can read.
func (rt *Router) countMutedRules(ctx context.Context, reader *muteReader, sm alerting.SilenceMatcher) (int, error) {
	lister, ok := rt.alertRules.(ruleLister)
	if !ok {
		return 0, nil
	}
	rules, err := lister.ListRules(ctx)
	if err != nil {
		return 0, fmt.Errorf("api: count muted rules: %w", err)
	}
	n := 0
	for i := range rules {
		rule := rules[i]
		if hidden, err := reader.databaseHidden(&rule); err != nil {
			return 0, err
		} else if hidden {
			continue
		}
		apps, err := reader.ruleApps(ctx, &rule)
		if err != nil {
			return 0, err
		}
		if !rule.Enabled || !reader.sees(apps, len(apps) > 0) {
			continue
		}
		if len(apps) == 0 && !alerting.WatchesWholeServer(rule) {
			// A rule for every app is muted for the named apps only.
			apps = sm.Apps
		}
		if len(apps) == 0 {
			apps = []string{""}
		}
		for _, app := range apps {
			ac := alerting.AlertContext{RuleID: rule.ID, Kind: string(rule.Kind), Metric: rule.Metric, App: app, Labels: rule.Labels, Severity: rule.Severity,
				WholeServer: alerting.WatchesWholeServer(rule)}
			if len(sm.Nodes) > 0 && app != "" {
				ac.NodeID, ac.NodeName = rt.appNode(ctx, app)
			}
			if sm.Matches(ac) {
				n++
				break
			}
		}
	}
	return n, nil
}
