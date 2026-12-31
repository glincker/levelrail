package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const functionRulePrefix = "function:"

// FunctionRoute is one path a function answers on, stored as a forwarder rule on the domain.
type FunctionRoute struct {
	Domain      string `json:"domain"`
	Path        string `json:"path"`
	StripPrefix bool   `json:"strip_prefix"`
}

type functionRouteRequest struct {
	Domain      string `json:"domain"`
	Path        string `json:"path"`
	StripPrefix *bool  `json:"strip_prefix,omitempty"`
}

type functionRoutesResponse struct {
	Routes []FunctionRoute `json:"routes"`
}

func functionRuleName(fn string) string { return functionRulePrefix + fn }

func normalizeFunctionPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "", fmt.Errorf("path must name a prefix below /, for example /hello")
	}
	return p, nil
}

// domainAttachedTo names the app domain is attached to, or "".
func (rt *Router) domainAttachedTo(ctx context.Context, domain string) (string, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range svcs {
		for _, d := range s.Domains {
			if d == domain {
				return s.Name, nil
			}
		}
	}
	return "", nil
}

// functionGone reports that no app has this name any more, only its leftover rules.
func (rt *Router) functionGone(ctx context.Context, name string) (bool, error) {
	_, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return true, nil
	}
	return false, err
}

// functionAppAvailable reports whether the caller holds ability on the domain app and it shares the
// function's project. A deleted function has no scope left to compare, so only the domain app counts.
func (rt *Router) functionAppAvailable(r *http.Request, gone bool, name, app, ability string) (bool, error) {
	if gone {
		return rt.callerCan(r, ability)(app), nil
	}
	return rt.linkedAppAvailable(r, name, app, ability)
}

// requireFunctionDomain returns the app that owns domain when the caller may deploy
// it and it shares the function's project. A refusal reads like an unknown domain.
func (rt *Router) requireFunctionDomain(w http.ResponseWriter, r *http.Request, gone bool, name, domain string) (string, bool) {
	owner, err := rt.domainAttachedTo(r.Context(), domain)
	available := false
	if err == nil && owner != "" {
		available, err = rt.functionAppAvailable(r, gone, name, owner, AbilityDeploy)
	}
	if err != nil {
		rt.internalError(w, "api: function route: check domain owner failed", err, slog.String("domain", domain))
		return "", false
	}
	if !available {
		writeError(w, http.StatusNotFound, fmt.Sprintf("domain %q is not attached to any app; add it to an app first", domain))
		return "", false
	}
	return owner, true
}

func (rt *Router) loadForwarders(ctx context.Context, domain string) (trafficpolicy.Forwarders, error) {
	var fw trafficpolicy.Forwarders
	row, found, err := rt.domainPolicy.store.GetDomainTrafficPolicy(ctx, domain, trafficpolicy.KindForwarders)
	if err != nil || !found {
		return fw, err
	}
	if err := json.Unmarshal(row.Spec, &fw); err != nil {
		return fw, fmt.Errorf("decode forwarders for %q: %w", domain, err)
	}
	return fw, nil
}

// handleSetFunctionRoute handles PUT /api/v1/functions/{name}/route: serve the
// function at <domain><path> through a forwarder rule on that domain.
func (rt *Router) handleSetFunctionRoute(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	req, ok := decodeJSON[functionRouteRequest](w, r, maxPolicyBody)
	if !ok {
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	path, err := normalizeFunctionPath(req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), name); err != nil {
		writeError(w, http.StatusNotFound, "function not found")
		return
	}
	owner, ok := rt.requireFunctionDomain(w, r, false, name, domain)
	if !ok {
		return
	}
	fw, err := rt.loadForwarders(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: set function route: load forwarders failed", err, slog.String("domain", domain))
		return
	}
	strip := req.StripPrefix == nil || *req.StripPrefix
	rule := trafficpolicy.Forwarder{
		Name:        functionRuleName(name),
		Match:       trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: path},
		Action:      trafficpolicy.ActionApp,
		App:         name,
		StripPrefix: strip,
	}
	fw.Rules = upsertFunctionRule(fw.Rules, rule)
	body, err := json.Marshal(fw)
	if err != nil {
		rt.internalError(w, "api: set function route: encode failed", err)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	rt.saveDomainPolicy(w, r, owner, domain, trafficpolicy.KindForwarders)
}

// upsertFunctionRule replaces the rule for the same function and path, else
// puts the new one first so a longer prefix is tried before the domain's own rules.
func upsertFunctionRule(rules []trafficpolicy.Forwarder, rule trafficpolicy.Forwarder) []trafficpolicy.Forwarder {
	fnRules := []trafficpolicy.Forwarder{rule}
	var rest []trafficpolicy.Forwarder
	for _, f := range rules {
		switch {
		case f.Name == rule.Name && f.Match.Path == rule.Match.Path:
		case isFunctionRule(f):
			fnRules = append(fnRules, f)
		default:
			rest = append(rest, f)
		}
	}
	sort.SliceStable(fnRules, func(i, j int) bool { return len(fnRules[i].Match.Path) > len(fnRules[j].Match.Path) })
	return append(fnRules, rest...)
}

func isFunctionRule(f trafficpolicy.Forwarder) bool {
	return strings.HasPrefix(f.Name, functionRulePrefix)
}

// storeForwarders writes the forwarder rules of domain, dropping the policy when none are left.
func (rt *Router) storeForwarders(ctx context.Context, domain string, rules []trafficpolicy.Forwarder) error {
	if len(rules) == 0 {
		return rt.domainPolicy.store.DeleteDomainTrafficPolicy(ctx, domain, trafficpolicy.KindForwarders)
	}
	spec, err := json.Marshal(trafficpolicy.Forwarders{Rules: rules})
	if err != nil {
		return err
	}
	return rt.domainPolicy.store.SetDomainTrafficPolicy(ctx, domain, trafficpolicy.KindForwarders, spec)
}

// cutFunctionRules removes the rules of function name on domain (one path, or all when path is "")
// and returns them.
func (rt *Router) cutFunctionRules(ctx context.Context, domain, name, path string) ([]trafficpolicy.Forwarder, error) {
	fw, err := rt.loadForwarders(ctx, domain)
	if err != nil {
		return nil, err
	}
	var kept, cut []trafficpolicy.Forwarder
	for _, f := range fw.Rules {
		if f.Name == functionRuleName(name) && (path == "" || f.Match.Path == path) {
			cut = append(cut, f)
			continue
		}
		kept = append(kept, f)
	}
	if len(cut) == 0 {
		return nil, nil
	}
	if err := rt.storeForwarders(ctx, domain, kept); err != nil {
		return nil, err
	}
	return cut, nil
}

// parkedFunctionRoute is a route of a deleted function, kept on the undo entry with the app that held its domain.
type parkedFunctionRoute struct {
	Domain string                  `json:"domain"`
	Owner  string                  `json:"owner"`
	Rule   trafficpolicy.Forwarder `json:"rule"`
}

// undoFunctionRoutes lists name's routes for the undo entry.
func (rt *Router) undoFunctionRoutes(ctx context.Context, name string) []parkedFunctionRoute {
	warn := func(err error) {
		rt.logger.Warn("api: delete app: list function routes failed", slog.String("error", err.Error()), slog.String("name", name))
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		warn(err)
		return nil
	}
	var out []parkedFunctionRoute
	seen := map[string]bool{}
	for _, s := range svcs {
		for _, d := range s.Domains {
			if seen[d] {
				continue
			}
			seen[d] = true
			fw, err := rt.loadForwarders(ctx, d)
			if err != nil {
				warn(err)
				continue
			}
			for _, f := range fw.Rules {
				if f.Name == functionRuleName(name) {
					out = append(out, parkedFunctionRoute{Domain: d, Owner: s.Name, Rule: f})
				}
			}
		}
	}
	return out
}

// removeAppFunctionRoutes drops the routes of a deleted app, which would otherwise answer 502. own are
// its domains, no longer listed once it is gone.
func (rt *Router) removeAppFunctionRoutes(ctx context.Context, name string, own []string) {
	warn := func(msg string, err error) {
		rt.logger.Warn("api: delete app: "+msg, slog.String("error", err.Error()), slog.String("name", name))
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		warn("list apps for function routes failed", err)
	}
	domains := slices.Clone(own)
	for _, s := range svcs {
		domains = append(domains, s.Domains...)
	}
	slices.Sort(domains)
	for _, d := range slices.Compact(domains) {
		if _, err := rt.cutFunctionRules(ctx, d, name, ""); err != nil {
			warn("remove function route on "+d+" failed", err)
		}
	}
}

// restoreAppFunctionRoutes puts parked routes back. A domain that left the app holding it at delete,
// or a path taken since, is left alone.
func (rt *Router) restoreAppFunctionRoutes(ctx context.Context, name string, parked []parkedFunctionRoute) {
	if len(parked) == 0 {
		return
	}
	warn := func(msg string, err error) {
		rt.logger.Warn("api: restore app: "+msg, slog.String("error", err.Error()), slog.String("name", name))
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		warn("list apps for function routes failed", err)
		return
	}
	for _, p := range parked {
		held := slices.ContainsFunc(svcs, func(s store.DesiredService) bool {
			return s.Name == p.Owner && slices.Contains(s.Domains, p.Domain)
		})
		if !held || p.Rule.Name != functionRuleName(name) {
			continue
		}
		fw, err := rt.loadForwarders(ctx, p.Domain)
		if err != nil {
			warn("read function routes on "+p.Domain+" failed", err)
			continue
		}
		if slices.ContainsFunc(fw.Rules, func(f trafficpolicy.Forwarder) bool { return f.Match.Path == p.Rule.Match.Path }) {
			continue
		}
		if err := rt.storeForwarders(ctx, p.Domain, upsertFunctionRule(fw.Rules, p.Rule)); err != nil {
			warn("restore function route on "+p.Domain+" failed", err)
		}
	}
}

// functionRoutes returns the routes of one function on domains whose app the caller
// holds ability on. hidden reports that it also has routes on other domains.
func (rt *Router) functionRoutes(r *http.Request, gone bool, name, ability string) (out []FunctionRoute, hidden bool, err error) {
	ctx := r.Context()
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	out = []FunctionRoute{}
	for _, s := range svcs {
		for _, d := range s.Domains {
			if seen[d] {
				continue
			}
			seen[d] = true
			fw, err := rt.loadForwarders(ctx, d)
			if err != nil {
				return nil, false, err
			}
			var found []FunctionRoute
			for _, f := range fw.Rules {
				if f.Name == functionRuleName(name) {
					found = append(found, FunctionRoute{Domain: d, Path: f.Match.Path, StripPrefix: f.StripPrefix})
				}
			}
			if len(found) == 0 {
				continue
			}
			available, err := rt.functionAppAvailable(r, gone, name, s.Name, ability)
			if err != nil {
				return nil, false, err
			}
			if !available {
				hidden = true
				continue
			}
			out = append(out, found...)
		}
	}
	return out, hidden, nil
}

const functionRoutesNotFound = "function route not found"

// handleListFunctionRoutes handles GET /api/v1/functions/{name}/route.
func (rt *Router) handleListFunctionRoutes(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	gone, err := rt.functionGone(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list function routes failed", err)
		return
	}
	routes, hidden, err := rt.functionRoutes(r, gone, name, AbilityRead)
	if err != nil {
		rt.internalError(w, "api: list function routes failed", err)
		return
	}
	if hidden && len(routes) == 0 {
		writeError(w, http.StatusNotFound, functionRoutesNotFound)
		return
	}
	writeJSON(w, http.StatusOK, functionRoutesResponse{Routes: routes})
}

// handleDeleteFunctionRoute handles DELETE /api/v1/functions/{name}/route
// with ?domain=&path= (both optional, none removes every route of the function).
func (rt *Router) handleDeleteFunctionRoute(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	wantDomain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	wantPath := strings.TrimRight(strings.TrimSpace(r.URL.Query().Get("path")), "/")
	// Held to the end, so a same-name function created meanwhile keeps its own route.
	defer lockAppName(name)()
	gone, err := rt.functionGone(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: delete function route failed", err)
		return
	}
	if wantDomain != "" {
		if _, ok := rt.requireFunctionDomain(w, r, gone, name, wantDomain); !ok {
			return
		}
	}
	routes, hidden, err := rt.functionRoutes(r, gone, name, AbilityDeploy)
	if err != nil {
		rt.internalError(w, "api: delete function route failed", err)
		return
	}
	// Removing every route is all or nothing.
	if wantDomain == "" && hidden {
		writeError(w, http.StatusNotFound, functionRoutesNotFound)
		return
	}
	byDomain := map[string]bool{}
	for _, fr := range routes {
		if wantDomain == "" || fr.Domain == wantDomain {
			byDomain[fr.Domain] = true
		}
	}
	removed := 0
	for domain := range byDomain {
		cut, err := rt.cutFunctionRules(r.Context(), domain, name, wantPath)
		if err != nil {
			rt.internalError(w, "api: delete function route failed", err, slog.String("domain", domain))
			return
		}
		removed += len(cut)
	}
	if removed > 0 {
		rt.nudgeReconciler()
	}
	rest, _, err := rt.functionRoutes(r, gone, name, AbilityDeploy)
	if err != nil {
		rt.internalError(w, "api: delete function route failed", err)
		return
	}
	writeJSON(w, http.StatusOK, functionRoutesResponse{Routes: rest})
}
