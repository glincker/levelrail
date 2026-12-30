package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

// What an app leaves outside its own rows. DNS is chosen with remove_dns, the others with cleanup.
const (
	removalWebhook  = "webhook"
	removalDNS      = "dns"
	removalAlerts   = "alerts"
	removalStatus   = "status"
	removalMonitors = "monitors"
)

// Why something is kept. The dashboard translates these, other clients print the message.
const (
	removalReasonNoAccess     = "no_access"
	removalReasonByHand       = "added_by_hand"
	removalReasonOwnerUnknown = "owner_unknown"
	removalReasonNotRecorded  = "not_recorded"
	removalReasonUnsupported  = "unsupported"
	removalReasonShared       = "shared"
	removalReasonOnStatusPage = "on_status_page"
	removalReasonInUse        = "in_use"
	removalReasonUnconfirmed  = "unconfirmed"
	removalReasonUnreadable   = "unreadable"
	removalReasonFailed       = "failed"
	removalReasonDNSFailed    = "dns_failed"
	removalReasonDNSChanged   = "dns_changed"
)

var removalMessages = map[string]string{
	removalReasonNoAccess:     "you may not change this",
	removalReasonByHand:       "it was added by hand; remove it in the repository settings if nothing else uses it",
	removalReasonOwnerUnknown: "it is not known who added it; check it in the repository settings",
	removalReasonNotRecorded:  "no record of adding a webhook; if you added one by hand, remove it in the repository settings",
	removalReasonUnsupported:  "the connected git account cannot remove webhooks; remove it in the repository settings",
	removalReasonShared:       "another app uses the same address",
	removalReasonOnStatusPage: "it is still shown on the status page",
	removalReasonInUse:        "an app with this name uses it again",
	removalReasonUnconfirmed:  "the git host did not confirm the removal; check it in the repository settings",
	removalReasonUnreadable:   "this could not be read, so nothing was removed",
	removalReasonFailed:       "removing it failed; repeat the delete with the same cleanup",
	removalReasonDNSFailed:    "the DNS provider did not confirm the removal; check the record there",
	removalReasonDNSChanged:   "the record is already gone or was changed since, so it was left alone",
}

// removalItem is one thing that belongs to the app by a recorded id, address or exact host.
type removalItem struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Detail    string `json:"detail,omitempty"`
	Removable bool   `json:"removable"`
	Reason    string `json:"reason,omitempty"`
	Message   string `json:"message,omitempty"`
}

// keep marks the item as staying, always with a reason.
func (i removalItem) keep(reason string) removalItem {
	// ref: 842dfbae8dc7
	i.Removable, i.Reason, i.Message = false, reason, removalMessages[reason]
	return i
}

type removalGroup struct {
	Kind string `json:"kind"`
	// Allowed is false when the caller may not remove this kind; its items are then left out.
	Allowed bool          `json:"allowed"`
	Items   []removalItem `json:"items"`
	// AfterUndo means the removal waits until the undo window ends.
	AfterUndo bool   `json:"after_undo,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Message   string `json:"message,omitempty"`
}

// removalReference is one place another app points at this one. Values are never included.
type removalReference struct {
	App    string `json:"app"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

type appRemovalPlan struct {
	App    string             `json:"app"`
	Groups []removalGroup     `json:"groups"`
	UsedBy []removalReference `json:"used_by"`
	// UsedByHidden counts further apps the caller may not see.
	UsedByHidden int `json:"used_by_hidden"`
	// UsedByIncomplete is true when a source of references could not be read.
	UsedByIncomplete bool `json:"used_by_incomplete,omitempty"`
	// EncryptedChecked is always false: values in secret storage are not compared.
	EncryptedChecked bool   `json:"encrypted_checked"`
	Note             string `json:"note"`
}

const removalPlanNote = "Only plain variables of other apps were checked. Variables kept in secret storage are not read, so an app may still use this one."

// removalHosts are the hosts the app serves. Shared ones are also served by another app, a static site
// or a standalone domain.
type removalHosts struct {
	own    map[string]bool
	shared map[string]bool
}

func removalHostName(raw string) string {
	host, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), "/")
	return strings.TrimSuffix(host, ".")
}

func (rt *Router) removalServiceHosts(ctx context.Context, svc store.DesiredService) (map[string]bool, error) {
	out := map[string]bool{}
	add := func(domains []string) {
		for _, d := range domains {
			// A wildcard names no single host, so nothing is matched through it.
			if h := removalHostName(d); h != "" && !strings.Contains(h, "*") {
				out[h] = true
			}
		}
	}
	add(svc.Domains)
	lister, ok := rt.apps.(serviceEnvironmentDomainStore)
	if !ok {
		return out, nil
	}
	sets, err := lister.ListServiceEnvironmentDomains(ctx, svc.Name)
	if err != nil {
		return nil, fmt.Errorf("list environment domains of %q: %w", svc.Name, err)
	}
	for _, set := range sets {
		add(set)
	}
	return out, nil
}

func (rt *Router) removalHostsOf(ctx context.Context, svc store.DesiredService) (removalHosts, error) {
	h := removalHosts{shared: map[string]bool{}}
	var err error
	if h.own, err = rt.removalServiceHosts(ctx, svc); err != nil || len(h.own) == 0 {
		return h, err
	}
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return h, fmt.Errorf("list apps: %w", err)
	}
	for _, other := range all {
		if other.Name == svc.Name {
			continue
		}
		theirs, err := rt.removalServiceHosts(ctx, other)
		if err != nil {
			return h, err
		}
		for host := range theirs {
			if h.own[host] {
				h.shared[host] = true
			}
		}
	}
	others, err := rt.removalOtherHosts(ctx, svc.Name)
	if err != nil {
		return h, err
	}
	for _, d := range others {
		if host := removalHostName(d); h.own[host] {
			h.shared[host] = true
		}
	}
	return h, nil
}

// removalOtherHosts lists the domains served without an app: static sites and standalone domains.
// The site named like the app is left out, it goes with the app.
func (rt *Router) removalOtherHosts(ctx context.Context, app string) ([]string, error) {
	var out []string
	if rt.staticSites != nil {
		sites, err := rt.staticSites.ListStaticSites(ctx)
		if err != nil {
			return nil, fmt.Errorf("list static sites: %w", err)
		}
		for _, s := range sites {
			if s.Name != app {
				out = append(out, s.Domains...)
			}
		}
	}
	if st, ok := rt.apps.(interface {
		ListStandaloneDomains(ctx context.Context) ([]store.StandaloneDomain, error)
	}); ok {
		list, err := st.ListStandaloneDomains(ctx)
		if err != nil {
			return nil, fmt.Errorf("list standalone domains: %w", err)
		}
		for _, d := range list {
			out = append(out, d.Domain)
		}
	}
	return out, nil
}

// removalWebhookItems reads the recorded owner of the app's webhook. Only a hook recorded as added by
// this control plane is removable, at exactly the address it was added with.
func (rt *Router) removalWebhookItems(ctx context.Context, name string) ([]removalItem, *store.GitSource, error) {
	if rt.gitSources == nil {
		return nil, nil, nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("load git source: %w", err)
	}
	path := gitSourceWebhookPath(name)
	repo := maskRepoURL(gs.RepoURL)
	unknown := removalItem{Name: path, Detail: repo}
	if rt.gitSourceSecrets == nil {
		return []removalItem{unknown.keep(removalReasonNotRecorded)}, gs, nil
	}
	base := rt.rememberedWebhookBase(ctx, name)
	owner, err := rt.webhookOwner(ctx, name)
	if err != nil {
		unknown.Name = base + path
		return []removalItem{unknown.keep(removalReasonOwnerUnknown)}, gs, nil
	}
	if by, ok := strings.CutPrefix(owner, webhookOwnerOther); ok {
		return []removalItem{removalItem{Name: by + path, Detail: repo}.keep(removalReasonByHand)}, gs, nil
	}
	ours, ok := strings.CutPrefix(owner, webhookOwnerSelf)
	if !ok || ours == "" {
		if base == "" {
			return []removalItem{unknown.keep(removalReasonNotRecorded)}, gs, nil
		}
		unknown.Name = base + path
		return []removalItem{unknown.keep(removalReasonOwnerUnknown)}, gs, nil
	}
	item := removalItem{Name: ours + path, Detail: repo, Removable: true}
	if provider, known := rt.webhookProvider(ctx, *gs); !known || !rt.webhookIsReplaceable(provider) {
		item = item.keep(removalReasonUnsupported)
	}
	out := []removalItem{item}
	// An address change that could not remove the earlier hook leaves it remembered here.
	if base != "" && base != ours {
		out = append(out, removalItem{Name: base + path, Detail: repo}.keep(removalReasonOwnerUnknown))
	}
	return out, gs, nil
}

func (rt *Router) removalAlertItems(ctx context.Context, svc store.DesiredService) ([]removalItem, error) {
	if rt.alertRules == nil {
		return nil, nil
	}
	rules, err := rt.alertRules.ListRulesForResource(ctx, resourceIDForApp(svc.Name))
	if err != nil {
		return nil, fmt.Errorf("list alert rules: %w", err)
	}
	out := make([]removalItem, 0, len(rules))
	for _, rule := range rules {
		out = append(out, removalItem{ID: rule.ID, Name: rule.Name, Detail: string(rule.Kind), Removable: true})
	}
	owned, err := rt.alertRules.ListRulesByOwnerApp(ctx, svc.Name)
	if err != nil {
		return nil, fmt.Errorf("list alert rules of the app's databases: %w", err)
	}
	for _, rule := range owned {
		if databaseScopedRule(svc.Name, rule) {
			out = append(out, removalItem{ID: rule.ID, Name: rule.Name, Detail: rule.ResourceID, Removable: true})
		}
	}
	hosts, err := rt.removalHostsOf(ctx, svc)
	if err != nil {
		return nil, err
	}
	for _, host := range sortedKeys(hosts.own) {
		scoped, err := rt.alertRules.ListRulesForResource(ctx, domainScopePrefix+host)
		if err != nil {
			return nil, fmt.Errorf("list alert rules of a domain: %w", err)
		}
		for _, rule := range scoped {
			if rule.Kind != alerting.KindDomainTrafficDrop {
				continue
			}
			item := removalItem{ID: rule.ID, Name: rule.Name, Detail: host, Removable: true}
			if hosts.shared[host] {
				item = item.keep(removalReasonShared)
			}
			out = append(out, item)
		}
	}
	return out, nil
}

func removalMonitorHost(m monitor.Monitor) string {
	switch m.Kind {
	case monitor.KindHTTP, monitor.KindAPI, monitor.KindWebSocket:
		u, err := url.Parse(m.Spec.URL)
		if err != nil {
			return ""
		}
		return removalHostName(u.Hostname())
	case monitor.KindTCP, monitor.KindTLS, monitor.KindDNS, monitor.KindPing:
		return removalHostName(m.Spec.Host)
	}
	return ""
}

func (rt *Router) removalMonitorItems(ctx context.Context, svc store.DesiredService) ([]removalItem, error) {
	engine := rt.monitorSvc()
	if engine == nil {
		return nil, nil
	}
	hosts, err := rt.removalHostsOf(ctx, svc)
	if err != nil || len(hosts.own) == 0 {
		return nil, err
	}
	list, err := engine.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list monitors: %w", err)
	}
	var out []removalItem
	for _, m := range list {
		host := removalMonitorHost(m)
		if host == "" || !hosts.own[host] {
			continue
		}
		item := removalItem{ID: m.ID, Name: m.Name, Detail: host, Removable: true}
		if hosts.shared[host] {
			item = item.keep(removalReasonShared)
		}
		out = append(out, item)
	}
	return out, nil
}

func (rt *Router) removalStatusItems(ctx context.Context, svc store.DesiredService) ([]removalItem, error) {
	if rt.statusPage == nil || rt.statusView == nil {
		return nil, nil
	}
	list, err := rt.statusPage.ListStatusComponents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list status components: %w", err)
	}
	if len(list) == 0 {
		return nil, nil
	}
	hosts, err := rt.removalHostsOf(ctx, svc)
	if err != nil {
		return nil, err
	}
	watched, err := rt.removalMonitorItems(ctx, svc)
	if err != nil {
		return nil, err
	}
	var out []removalItem
	for _, c := range list {
		item := removalItem{ID: c.ID, Name: c.DisplayName, Detail: c.Kind, Removable: true}
		host := ""
		switch c.Kind {
		case statuspage.KindApp:
			if c.Target != svc.Name {
				continue
			}
		case statuspage.KindDomain:
			host = removalHostName(c.Target)
		case statuspage.KindCheck:
			u, err := url.Parse(c.Target)
			if err != nil {
				continue
			}
			host = removalHostName(u.Hostname())
		case statuspage.KindMonitor:
			for _, m := range watched {
				if m.ID == c.Target {
					host = m.Detail
				}
			}
		}
		if c.Kind != statuspage.KindApp && !hosts.own[host] {
			continue
		}
		if hosts.shared[host] {
			item = item.keep(removalReasonShared)
		}
		out = append(out, item)
	}
	return out, nil
}

func (rt *Router) removalDNSItems(ctx context.Context, svc store.DesiredService) ([]removalItem, error) {
	ms := rt.managedDNS()
	if ms == nil {
		return nil, nil
	}
	var out []removalItem
	for _, d := range svc.Domains {
		rows, err := ms.ListManagedDNSRecords(ctx, d)
		if err != nil {
			return nil, fmt.Errorf("list dns records: %w", err)
		}
		for _, row := range rows {
			out = append(out, removalItem{Name: row.Domain, Detail: row.RecordType + " " + row.Value, Removable: true})
		}
	}
	return out, nil
}

// removalItemsOf lists one kind. The git source is set for the webhook only.
func (rt *Router) removalItemsOf(ctx context.Context, svc store.DesiredService, kind string) (items []removalItem, gs *store.GitSource, err error) {
	switch kind {
	case removalWebhook:
		return rt.removalWebhookItems(ctx, svc.Name)
	case removalDNS:
		items, err = rt.removalDNSItems(ctx, svc)
	case removalAlerts:
		items, err = rt.removalAlertItems(ctx, svc)
	case removalStatus:
		items, err = rt.removalStatusItems(ctx, svc)
	case removalMonitors:
		items, err = rt.removalMonitorItems(ctx, svc)
	}
	return items, nil, err
}

// mayRemoveKind reports whether the caller could remove this kind directly, so a delete never lends more access.
func (rt *Router) mayRemoveKind(r *http.Request, app, kind string) (bool, error) {
	ctx := r.Context()
	if ctx.Value(riskyApprovedKey{}) != nil {
		// Checked for the requester when the delete was parked; the replay has no caller of its own.
		return true, nil
	}
	switch kind {
	case removalAlerts, removalDNS:
		denied, err := rt.firstDeniedRef(r, AbilityWrite, []resourceRef{appRef(app)})
		return denied == nil && err == nil, err
	case removalWebhook:
		if !rt.mayActOutsideApp(r, AbilityWriteSensitive) {
			return false, nil
		}
		denied, err := rt.firstDeniedRef(r, AbilityWriteSensitive, []resourceRef{appRef(app)})
		return denied == nil && err == nil, err
	case removalStatus:
		return rt.mayOnInstanceResource(r, AbilityWrite, statusPageResource(r))
	case removalMonitors:
		return rt.mayOnInstanceResource(r, AbilityWrite, monitorsResource(r))
	}
	return false, nil
}

// mayActOutsideApp refuses workers and stack tokens, whose routes are bounded to their own apps.
func (rt *Router) mayActOutsideApp(r *http.Request, ability string) bool {
	if _, worker := systemCallerFrom(r.Context()); worker {
		return false
	}
	if _, stack := r.Context().Value(stackTokenCallKey{}).(*stackTokenCall); stack {
		return false
	}
	return rt.callerHasAbility(r, ability)
}

// mayOnInstanceResource answers like the resource's own routes, which are closed to team scoped callers.
func (rt *Router) mayOnInstanceResource(r *http.Request, ability, resource string) (bool, error) {
	if !rt.mayActOutsideApp(r, ability) {
		return false, nil
	}
	if scope, _ := callerTeamScope(r.Context()); scope != nil && !scope.instance {
		return false, nil
	}
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return false, fmt.Errorf("resolve caller: %w", err)
	}
	policies, err := rt.principalPolicies(r.Context(), principalType, principalID)
	if err != nil {
		return false, fmt.Errorf("list policies: %w", err)
	}
	allowed, hidden, err := rt.authorizeResourceInEnvironment(r.Context(), principalType, principalID, abilities, policies, ability, resource)
	return allowed && !hidden && err == nil, err
}

func (rt *Router) removalGroupFor(r *http.Request, svc store.DesiredService, kind string) removalGroup {
	g := removalGroup{Kind: kind, Items: []removalItem{}}
	fail := func(err error) removalGroup {
		rt.logger.Warn("api: app removal plan: read failed", slog.String("name", svc.Name), slog.String("kind", kind), slog.String("error", err.Error()))
		g.Reason, g.Message = removalReasonUnreadable, "this could not be read"
		return g
	}
	allowed, err := rt.mayRemoveKind(r, svc.Name, kind)
	if err != nil {
		return fail(err)
	}
	if g.Allowed = allowed; !allowed {
		g.Reason, g.Message = removalReasonNoAccess, removalMessages[removalReasonNoAccess]
		return g
	}
	items, _, err := rt.removalItemsOf(r.Context(), svc, kind)
	if err != nil {
		return fail(err)
	}
	g.Items = append(g.Items, items...)
	g.AfterUndo = kind == removalDNS && rt.recentlyDeleted() != nil && rt.recentlyDeletedWindow(r.Context()) > 0
	return g
}

// handleGetAppRemovalPlan lists what a delete of the app would leave behind outside it, and which other apps still point at it.
//
// It handles GET /api/v1/apps/{name}/removal-plan and changes nothing. Values of variables are never returned.
func (rt *Router) handleGetAppRemovalPlan(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: app removal plan: load app failed", err, slog.String("name", name))
		return
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: app removal plan: visibility failed", err, slog.String("name", name))
		return
	}
	plan := appRemovalPlan{App: name, Note: removalPlanNote}
	for _, kind := range []string{removalWebhook, removalDNS, removalAlerts, removalStatus, removalMonitors} {
		plan.Groups = append(plan.Groups, rt.removalGroupFor(r, *svc, kind))
	}
	refs, complete := rt.removalReferences(r.Context(), *svc)
	plan.UsedByIncomplete = !complete
	plan.UsedBy = []removalReference{}
	hidden := map[string]bool{}
	for _, ref := range refs {
		if canSee(ref.App) {
			plan.UsedBy = append(plan.UsedBy, ref)
		} else {
			hidden[ref.App] = true
		}
	}
	plan.UsedByHidden = len(hidden)
	writeJSON(w, http.StatusOK, plan)
}

const (
	removalRefStartOrder = "start_order"
	removalRefLink       = "link"
	removalRefVariable   = "variable"
)

// removalReferences finds the apps that name svc in their start order, links or plain variables.
// complete is false when one of the sources could not be read.
func (rt *Router) removalReferences(ctx context.Context, svc store.DesiredService) (refs []removalReference, complete bool) {
	complete = true
	failed := func(what string, err error) {
		complete = false
		rt.logger.Warn("api: app removal plan: read failed", slog.String("name", svc.Name), slog.String("step", what), slog.String("error", err.Error()))
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		failed("list apps", err)
		return nil, false
	}
	hosts, err := rt.removalServiceHosts(ctx, svc)
	if err != nil {
		failed("list domains", err)
	}
	var declared map[string][]startorder.Ref
	if st, ok := rt.apps.(interface {
		ListStartAfter(ctx context.Context) (map[string][]startorder.Ref, error)
	}); ok {
		if declared, err = st.ListStartAfter(ctx); err != nil {
			failed("list start order", err)
		}
	}
	links, _ := rt.apps.(appLinksStore)
	retained := rt.retainedDeployServices(ctx)
	alias := application.ServiceAlias(&svc)
	for _, other := range services {
		if other.Name == svc.Name || retained[other.Name] || store.IsCanaryService(other.Name) {
			continue
		}
		sibling := svc.AppID != "" && other.AppID == svc.AppID
		if removalStartsAfter(declared[other.Name], svc.Name) || sibling && removalDependsOn(other, svc.Name) {
			refs = append(refs, removalReference{App: other.Name, Kind: removalRefStartOrder})
		}
		if links != nil && len(hosts) > 0 {
			rows, err := links.ListAppLinks(ctx, other.Name)
			if err != nil {
				failed("list links", err)
			}
			for _, l := range rows {
				if u, err := url.Parse(l.URL); err == nil && hosts[removalHostName(u.Hostname())] {
					refs = append(refs, removalReference{App: other.Name, Kind: removalRefLink, Detail: l.Label})
				}
			}
		}
		for _, key := range slices.Sorted(maps.Keys(other.Env)) {
			if removalMentionsHost(other.Env[key], hosts) || sibling && removalAddresses(other.Env[key], alias) ||
				other.ProjectID == svc.ProjectID && holdsAppRef(other.Env[key], svc.Name) {
				refs = append(refs, removalReference{App: other.Name, Kind: removalRefVariable, Detail: key})
			}
		}
	}
	return refs, complete
}

func removalStartsAfter(declared []startorder.Ref, name string) bool {
	for _, d := range declared {
		if d.Kind == startorder.KindApp && d.Name == name {
			return true
		}
	}
	return false
}

func removalDependsOn(other store.DesiredService, name string) bool {
	for _, dep := range other.DependsOn {
		if other.AppID+"-"+dep == name {
			return true
		}
	}
	return false
}

// holdsAppRef reports whether value references app with ${apps.<app>.url} or internal_url.
func holdsAppRef(value, app string) bool {
	return slices.ContainsFunc(spec.AppRefPattern.FindAllStringSubmatch(value, -1), func(m []string) bool { return m[1] == app })
}

// removalMentionsHost reports whether value holds one of hosts as a whole host name.
func removalMentionsHost(value string, hosts map[string]bool) bool {
	if len(hosts) == 0 {
		return false
	}
	words := strings.FieldsFunc(strings.ToLower(value), func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-'
	})
	for _, word := range words {
		if hosts[strings.Trim(word, ".")] {
			return true
		}
	}
	return false
}

// removalAddresses matches a short network name only where the value is an address, so MODE=web is no match for web.
func removalAddresses(value, alias string) bool {
	if u, err := url.Parse(value); err == nil && u.Host != "" {
		return strings.EqualFold(u.Hostname(), alias)
	}
	host, _, err := net.SplitHostPort(value)
	return err == nil && strings.EqualFold(host, alias)
}
