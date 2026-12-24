package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

// removalSelectable are the values ?cleanup= accepts, in the order they run: a status entry goes before the monitor it shows.
var removalSelectable = []string{removalWebhook, removalAlerts, removalStatus, removalMonitors}

const (
	removalStateRemoved = "removed"
	removalStateKept    = "kept"
	removalStateUnclear = "unclear"
	// removalStateScheduled is a DNS record that goes when the undo window ends.
	removalStateScheduled = "scheduled"

	auditActionAppCleanup = "app.cleanup"
)

// removalResult is what happened to one chosen item. Unclear means the git host or DNS provider did not confirm, so it may still be there.
type removalResult struct {
	App  string `json:"app"`
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	// Detail is the repository of a webhook or the host of a monitor.
	Detail  string `json:"detail,omitempty"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// parseRemovalKinds reads ?cleanup=webhook,alerts or cleanup=all; an unknown name is an error, never ignored.
func parseRemovalKinds(q url.Values) ([]string, error) {
	// ref: 4920de48842b
	chosen := map[string]bool{}
	for _, raw := range q["cleanup"] {
		for _, k := range strings.Split(raw, ",") {
			k = strings.TrimSpace(k)
			switch {
			case k == "":
			case k == "all":
				for _, s := range removalSelectable {
					chosen[s] = true
				}
			case slices.Contains(removalSelectable, k):
				chosen[k] = true
			default:
				return nil, fmt.Errorf("cleanup must be all or a list of %s", strings.Join(removalSelectable, ", "))
			}
		}
	}
	var out []string
	for _, k := range removalSelectable {
		if chosen[k] {
			out = append(out, k)
		}
	}
	return out, nil
}

// heldDeletePath is the request an approval replays: only options the requester may use are kept.
// Data removal is left out, an approved delete never destroys volumes.
func (rt *Router) heldDeletePath(r *http.Request, name string, kinds []string) string {
	var allowed []string
	for _, k := range kinds {
		if ok, err := rt.mayRemoveKind(r, name, k); err != nil {
			rt.logger.Warn("api: delete app: check cleanup access failed", slog.String("name", name), slog.String("kind", k), slog.String("error", err.Error()))
		} else if ok {
			allowed = append(allowed, k)
		}
	}
	q := removalQuery(allowed, r.URL.Query().Get("remove_dns") == "true")
	if q == "" {
		return ""
	}
	return "/api/v1/apps/" + name + q
}

func removalQuery(kinds []string, removeDNS bool) string {
	var parts []string
	if len(kinds) > 0 {
		parts = append(parts, "cleanup="+strings.Join(kinds, ","))
	}
	if removeDNS {
		parts = append(parts, "remove_dns=true")
	}
	if len(parts) == 0 {
		return ""
	}
	return "?" + strings.Join(parts, "&")
}

// approvedDeleteOptions reads the options from a stored path; anything unreadable means no options.
func approvedDeleteOptions(heldPath string) (kinds []string, removeDNS bool) {
	_, raw, ok := strings.Cut(heldPath, "?")
	if !ok {
		return nil, false
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return nil, false
	}
	kinds, err = parseRemovalKinds(q)
	if err != nil {
		return nil, false
	}
	return kinds, q.Get("remove_dns") == "true"
}

func approvedDeleteQuery(heldPath string) string {
	return removalQuery(approvedDeleteOptions(heldPath))
}

// approvalAlsoRemoves lists what approving a parked delete removes besides the app, exactly as the replay reads it.
func approvalAlsoRemoves(a store.DeployApproval) []string {
	if a.Action != store.DeployApprovalActionDeleteApp {
		return nil
	}
	kinds, dns := approvedDeleteOptions(a.HeldPath)
	if dns {
		kinds = append(kinds, removalDNS)
	}
	return kinds
}

var removalLabels = map[string]string{
	removalWebhook:  "repository webhook",
	removalDNS:      "DNS records",
	removalAlerts:   "alert rules",
	removalStatus:   "status page entry",
	removalMonitors: "uptime monitors",
}

// approvalRemovesLabels is approvalAlsoRemoves in words, for chat and email.
func approvalRemovesLabels(a store.DeployApproval) []string {
	var out []string
	for _, k := range approvalAlsoRemoves(a) {
		out = append(out, removalLabels[k])
	}
	return out
}

// dnsRemovalResults turns the outcome per record of one domain into cleanup results.
func dnsRemovalResults(app, domain string, list []domainDNSResult, err error) []removalResult {
	unclear := removalResult{App: app, Kind: removalDNS, Name: domain, State: removalStateUnclear, Reason: removalReasonDNSFailed, Message: removalMessages[removalReasonDNSFailed]}
	if err != nil {
		return []removalResult{unclear}
	}
	var out []removalResult
	for _, d := range list {
		res := unclear
		switch d.DNS {
		case dnsResultDeleted:
			res.State, res.Reason, res.Message = removalStateRemoved, "", ""
		case dnsResultLeftInPlace:
			res.State, res.Reason, res.Message = removalStateKept, removalReasonDNSChanged, removalMessages[removalReasonDNSChanged]
		}
		if d.Record != nil {
			res.Detail = d.Record.Type + " " + d.Record.Value
		}
		out = append(out, res)
	}
	return out
}

// scheduledDNSRemoval lists the records the undo sweep will remove. Call it while the app exists.
func (rt *Router) scheduledDNSRemoval(ctx context.Context, svc store.DesiredService) []removalResult {
	res := removalResult{App: svc.Name, Kind: removalDNS, State: removalStateScheduled, Message: "it is removed when the undo window ends"}
	items, err := rt.removalDNSItems(ctx, svc)
	if err != nil {
		rt.logger.Warn("api: delete app: list dns records failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return []removalResult{res}
	}
	var out []removalResult
	for _, item := range items {
		res.Name, res.Detail = item.Name, item.Detail
		out = append(out, res)
	}
	return out
}

type preparedRemoval struct {
	kind string
	item removalItem
}

// appCleanup is what a delete will remove outside the app, read while the app still exists.
type appCleanup struct {
	app       string
	gitSource *store.GitSource
	items     []preparedRemoval
	notes     []removalResult
}

// prepareAppCleanup reads the chosen kinds and changes nothing. It returns nil when nothing was chosen.
func (rt *Router) prepareAppCleanup(r *http.Request, svc store.DesiredService, kinds []string) *appCleanup {
	return rt.prepareAppCleanupAs(r, svc, kinds, func(kind string) (bool, error) { return rt.mayRemoveKind(r, svc.Name, kind) })
}

func (rt *Router) prepareAppCleanupAs(r *http.Request, svc store.DesiredService, kinds []string, may func(kind string) (bool, error)) *appCleanup {
	if len(kinds) == 0 {
		return nil
	}
	ctx := r.Context()
	c := &appCleanup{app: svc.Name}
	statusGoes := false
	for _, kind := range kinds {
		allowed, err := may(kind)
		var items []removalItem
		var gs *store.GitSource
		if err == nil && allowed {
			items, gs, err = rt.removalItemsOf(ctx, svc, kind)
		}
		if err == nil && kind == removalMonitors && !statusGoes {
			items, err = rt.keepShownMonitors(ctx, items)
		}
		if err != nil {
			rt.logger.Warn("api: app cleanup: read failed", slog.String("name", svc.Name), slog.String("kind", kind), slog.String("error", err.Error()))
			c.notes = append(c.notes, keptResult(svc.Name, kind, removalReasonUnreadable))
			continue
		}
		if !allowed {
			c.notes = append(c.notes, keptResult(svc.Name, kind, removalReasonNoAccess))
			continue
		}
		statusGoes = statusGoes || kind == removalStatus
		if gs != nil {
			c.gitSource = gs
		}
		for _, item := range items {
			c.items = append(c.items, preparedRemoval{kind: kind, item: item})
		}
	}
	return c
}

func keptResult(app, kind, reason string) removalResult {
	return removalResult{App: app, Kind: kind, State: removalStateKept, Reason: reason, Message: removalMessages[reason]}
}

// keepShownMonitors keeps a monitor whose status page entry stays, or visitors would see an unknown state.
func (rt *Router) keepShownMonitors(ctx context.Context, items []removalItem) ([]removalItem, error) {
	if len(items) == 0 || rt.statusPage == nil {
		return items, nil
	}
	shown, err := rt.statusPage.ListStatusComponents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list status components: %w", err)
	}
	for i, item := range items {
		for _, c := range shown {
			if item.Removable && c.Kind == statuspage.KindMonitor && c.Target == item.ID {
				items[i] = item.keep(removalReasonOnStatusPage)
			}
		}
	}
	return items, nil
}

// removalUndoCategory names what a restore reports as lost, per cleanup kind.
var removalUndoCategory = map[string]string{removalAlerts: undoAlertRules, removalStatus: undoStatusEntry, removalMonitors: undoMonitors}

// undoCategories names what an undo cannot bring back because of this cleanup.
func (c *appCleanup) undoCategories() []string {
	if c == nil {
		return nil
	}
	var out []string
	for _, p := range c.items {
		category := removalUndoCategory[p.kind]
		if p.item.Removable && category != "" && !slices.Contains(out, category) {
			out = append(out, category)
		}
	}
	return out
}

// removalCategoryMissing reports whether a restored app still lacks what the cleanup removed.
func (rt *Router) removalCategoryMissing(ctx context.Context, app, category string) bool {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return false
	}
	kind := map[string]string{undoAlertRules: removalAlerts, undoStatusEntry: removalStatus, undoMonitors: removalMonitors}[category]
	items, _, err := rt.removalItemsOf(ctx, *svc, kind)
	return err == nil && len(items) == 0
}

// runAppCleanups removes what was prepared. Call it only after the delete succeeded. One deadline
// covers every git host call, so a silent host cannot hold a project delete once per app.
func (rt *Router) runAppCleanups(r *http.Request, list ...*appCleanup) []removalResult {
	ctx := context.WithoutCancel(r.Context())
	hostCtx, cancel := context.WithTimeout(ctx, webhookAutoRegisterTimeout)
	defer cancel()
	var out []removalResult
	for _, c := range list {
		if c == nil {
			continue
		}
		results := c.notes
		for _, p := range c.items {
			res := removalResult{App: c.app, Kind: p.kind, ID: p.item.ID, Name: p.item.Name, Detail: p.item.Detail, State: removalStateKept, Reason: p.item.Reason, Message: p.item.Message}
			if p.item.Removable {
				if p.kind == removalWebhook {
					res.State, res.Reason = rt.removeRecordedHook(ctx, hostCtx, c, p.item.Name)
				} else if err := rt.removeOutsideRow(ctx, p); err != nil {
					rt.logger.Warn("api: app cleanup: remove failed", slog.String("name", c.app), slog.String("kind", p.kind), slog.String("id", p.item.ID), slog.String("error", err.Error()))
					res.Reason = removalReasonFailed
				} else {
					res.State = removalStateRemoved
				}
				res.Message = removalMessages[res.Reason]
			}
			results = append(results, res)
		}
		if len(results) > 0 {
			rt.auditAppCleanup(r, c.app, results)
			out = append(out, results...)
		}
	}
	return out
}

// removeOutsideRow deletes one row by its recorded id; a row that is already gone counts as removed.
func (rt *Router) removeOutsideRow(ctx context.Context, p preparedRemoval) error {
	switch p.kind {
	case removalAlerts:
		return rt.alertRules.DeleteRule(ctx, p.item.ID)
	case removalStatus:
		c, err := rt.statusPage.GetStatusComponent(ctx, p.item.ID)
		if errors.Is(err, store.ErrStatusComponentNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("load status component: %w", err)
		}
		if err := rt.statusPage.DeleteStatusComponent(ctx, c.ID); err != nil {
			return err
		}
		rt.statusView.Invalidate()
		rt.emitStatusComponentEvent(ctx, c, "deleted")
		return nil
	case removalMonitors:
		engine := rt.monitorSvc()
		if engine == nil {
			return errors.New("uptime monitors were turned off")
		}
		if err := engine.Delete(ctx, p.item.ID); err != nil && !errors.Is(err, monitor.ErrNotFound) {
			return err
		}
		return nil
	}
	return fmt.Errorf("unknown cleanup %q", p.kind)
}

// removeRecordedHook removes the hook at exactly hookURL. The claim keeps a registration that is
// still running, or a new app of the same name, from losing or re-adding its hook here.
func (rt *Router) removeRecordedHook(ctx, hostCtx context.Context, c *appCleanup, hookURL string) (state, reason string) {
	release, ok := rt.claimWebhookRegistration(c.app)
	if !ok {
		return removalStateUnclear, removalReasonUnconfirmed
	}
	defer func() {
		// Somebody connected this name meanwhile and left the registration to this job.
		if release() {
			rt.autoRegisterWebhooks(ctx)
		}
	}()
	if _, err := rt.gitSources.GetGitSource(ctx, c.app); err == nil {
		return removalStateKept, removalReasonInUse
	} else if !errors.Is(err, store.ErrGitSourceNotFound) {
		return removalStateUnclear, removalReasonUnconfirmed
	}
	supported, err := rt.removeGitSourceHookChecked(hostCtx, *c.gitSource, hookURL)
	if err != nil {
		rt.logger.Warn("api: app cleanup: remove webhook failed", slog.String("name", c.app), slog.String("error", err.Error()))
		return removalStateUnclear, removalReasonUnconfirmed
	}
	if !supported {
		return removalStateKept, removalReasonUnsupported
	}
	return removalStateRemoved, ""
}

// repeatAppCleanup finishes the cleanup of an app that is already deleted, so a failed step can be
// tried again. done is true when it answered the request.
func (rt *Router) repeatAppCleanup(w http.ResponseWriter, r *http.Request, name string, kinds []string) (done bool) {
	if len(kinds) == 0 {
		return false
	}
	ctx := r.Context()
	defer lockAppName(name)()
	if _, err := rt.apps.GetDesiredService(ctx, name); !errors.Is(err, store.ErrServiceNotFound) {
		return false
	}
	svc := store.DesiredService{Name: name}
	may := func(kind string) (bool, error) { return rt.mayRemoveKind(r, name, kind) }
	entry, err := rt.liveDeleted(ctx, store.RecentlyDeletedApp, name)
	switch {
	case err == nil:
		if err := json.Unmarshal([]byte(entry.Snapshot), &svc); err != nil {
			rt.internalError(w, "api: app cleanup: read snapshot failed", err, slog.String("name", name))
			return true
		}
		// The app has no owner row any more, so its snapshot decides who may still change it.
		if ctx.Value(riskyApprovedKey{}) == nil && !rt.authorizeDeletedAppWrite(w, r, svc, name, "app not found", "cleaning up after") {
			return true
		}
		svc.Name = name
		may = func(kind string) (bool, error) {
			if kind == removalAlerts {
				return true, nil
			}
			return rt.mayRemoveKind(r, name, kind)
		}
	case !errors.Is(err, store.ErrRecentlyDeletedNotFound):
		rt.internalError(w, "api: app cleanup: load undo entry failed", err, slog.String("name", name))
		return true
	default:
		// Nothing says whose app this was, so only instance callers may finish it.
		if scope, _ := callerTeamScope(ctx); scope != nil && !scope.instance {
			return false
		}
	}
	prepared := rt.prepareAppCleanupAs(r, svc, kinds, may)
	if len(prepared.items) == 0 {
		return false
	}
	results := rt.runAppCleanups(r, prepared)
	if entry.Snapshot != "" {
		rt.noteCleanedForUndo(ctx, entry, svc, results)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "cleanup": results})
	return true
}

// noteCleanedForUndo adds what a repeated cleanup removed to the undo entry, so a restore names it.
// The caller holds the app name lock.
func (rt *Router) noteCleanedForUndo(ctx context.Context, entry store.RecentlyDeleted, svc store.DesiredService, results []removalResult) {
	needs := splitUndoLabel(svc.Labels[undoNeedsLabel])
	before := len(needs)
	for _, res := range results {
		if category := removalUndoCategory[res.Kind]; res.State == removalStateRemoved && category != "" && !slices.Contains(needs, category) {
			needs = append(needs, category)
		}
	}
	if len(needs) == before {
		return
	}
	labels := maps.Clone(svc.Labels)
	if labels == nil {
		labels = map[string]string{}
	}
	labels[undoNeedsLabel] = strings.Join(needs, ".")
	svc.Labels = labels
	snapshot, err := json.Marshal(svc)
	if err == nil {
		entry.Snapshot = string(snapshot)
		err = rt.recentlyDeleted().AddRecentlyDeleted(context.WithoutCancel(ctx), entry)
	}
	if err != nil {
		rt.logger.Warn("api: app cleanup: update undo entry failed", slog.String("name", entry.Name), slog.String("error", err.Error()))
	}
}

func (rt *Router) auditAppCleanup(r *http.Request, app string, results []removalResult) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: app cleanup audit id failed", slog.String("error", err.Error()))
		return
	}
	a := accessActor{kind: auditActorSystem, id: "deploy-approval", name: "deploy approval"}
	if r.Context().Value(riskyApprovedKey{}) == nil {
		a = rt.accessActor(r)
	}
	detail, _ := json.Marshal(map[string]any{"cleanup": results})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWrite, Method: http.MethodDelete, Path: "/api/v1/apps/" + app, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     auditActionAppCleanup, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: app cleanup audit save failed", slog.String("app", app), slog.String("error", err.Error()))
	}
}
