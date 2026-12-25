package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/errorcause"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const errorResourcePrefix = "service:"

// fleetErrorStore is the extra storage the inbox across apps needs.
type fleetErrorStore interface {
	ListFleetErrorIssues(ctx context.Context, f telemetry.FleetErrorFilter) ([]telemetry.FleetErrorIssue, error)
	MoveErrorIssueStatus(ctx context.Context, resourceID, fingerprint, from, to string) (string, bool, error)
	GetErrorIssueHead(ctx context.Context, resourceID, fingerprint string) (string, string, error)
}

// deployBuildStore reads recent deploys without their snapshots.
type deployBuildStore interface {
	ListDeployBuilds(ctx context.Context, serviceName string, limit int) ([]store.DeployAttempt, error)
}

type errorFleetItem struct {
	App string `json:"app"`
	telemetry.ErrorIssue
}

type errorFleetList struct {
	Issues    []errorFleetItem `json:"issues"`
	Truncated bool             `json:"truncated"`
}

type errorCauseRollback struct {
	App           string `json:"app"`
	DeployID      string `json:"deploy_id"`
	PreviousID    string `json:"previous_id"`
	PreviousLabel string `json:"previous_label"`
}

type errorCauseResource struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	SubjectKind string `json:"subject_kind,omitempty"`
	Subject     string `json:"subject,omitempty"`
	// Reason says why these errors are one group.
	Reason   string              `json:"reason"`
	SinceNs  int64               `json:"since_ns"`
	UntilNs  int64               `json:"until_ns"`
	Events   int64               `json:"events"`
	Apps     []string            `json:"apps"`
	Issues   []errorFleetItem    `json:"issues"`
	Rollback *errorCauseRollback `json:"rollback,omitempty"`
	// latestDeploy marks a deploy cause of the app's newest release.
	latestDeploy bool
}

type errorCauseList struct {
	Causes    []errorCauseResource `json:"causes"`
	Truncated bool                 `json:"truncated"`
	// Incomplete means some deploys or repositories could not be read.
	Incomplete bool `json:"incomplete"`
	// MaxChange is the most errors one status request may carry.
	MaxChange int `json:"max_change"`
}

type errorFleetQuery struct {
	status, project, text string
	apps                  []string
	since                 time.Time
	onlyNew, onlyReturned bool
	customSince           bool
}

func (rt *Router) errorFleetLimit(ctx context.Context, key string) int {
	// ref: 48e20213f297
	return rt.changesSettings().Limit(ctx, key)
}

func (rt *Router) errorFleetSince(ctx context.Context, now time.Time) time.Time {
	return now.Add(-time.Duration(rt.errorFleetLimit(ctx, runtimesettings.KeyErrorsFleetWindowHours)) * time.Hour)
}

// parseErrorFleetQuery reads the filters and answers itself when one is wrong or names an app the caller cannot read.
func (rt *Router) parseErrorFleetQuery(w http.ResponseWriter, r *http.Request, defaultStatus string) (errorFleetQuery, bool) {
	v := r.URL.Query()
	q := errorFleetQuery{status: v.Get("status"), project: v.Get("project"), text: strings.TrimSpace(v.Get("q"))}
	switch q.status {
	case "":
		q.status = defaultStatus
	case "all":
		q.status = ""
	case telemetry.ErrorStatusOpen, telemetry.ErrorStatusResolved, telemetry.ErrorStatusIgnored:
	default:
		writeError(w, http.StatusBadRequest, "status must be open, resolved, ignored or all")
		return q, false
	}
	switch v.Get("only") {
	case "":
	case "new":
		q.onlyNew = true
	case "returned":
		q.onlyReturned = true
	default:
		writeError(w, http.StatusBadRequest, "only must be new or returned")
		return q, false
	}
	for _, a := range strings.Split(v.Get("app"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			q.apps = append(q.apps, a)
		}
	}
	switch since := v.Get("since"); since {
	case "":
		q.since = rt.errorFleetSince(r.Context(), time.Now())
	default:
		q.customSince = true
		if d, err := time.ParseDuration(since); err == nil && d > 0 {
			q.since = time.Now().Add(-d)
		} else if t, err := time.Parse(time.RFC3339, since); err == nil {
			q.since = t
		} else {
			writeError(w, http.StatusBadRequest, "since must be a duration like 24h or an RFC3339 time")
			return q, false
		}
	}
	if len(q.apps) == 0 {
		return q, true
	}
	return q, rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRefs(q.apps)...)
}

// errorFleetScope is what the caller may read.
type errorFleetScope struct {
	// visible holds every readable app, so a cause can name one outside the filter.
	visible []store.DesiredService
	// apps are the readable apps matching the filter.
	apps []string
	// created is when an app's name was taken, so an earlier app of that name is left out.
	created map[string]time.Time
}

func (rt *Router) errorFleetScope(r *http.Request, q errorFleetQuery) (errorFleetScope, error) {
	var out errorFleetScope
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return out, fmt.Errorf("resolve app visibility: %w", err)
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		return out, fmt.Errorf("list apps: %w", err)
	}
	projectID := q.project
	if projectID != "" {
		projects, err := rt.projects.ListProjects(r.Context())
		if err != nil {
			return out, fmt.Errorf("list projects: %w", err)
		}
		for _, p := range projects {
			if p.Name == q.project {
				projectID = p.ID
			}
		}
	}
	born, err := rt.appCreationTimes(r.Context())
	if err != nil {
		return out, err
	}
	out.created = map[string]time.Time{}
	for i := range svcs {
		s := svcs[i]
		if at, ok := born[s.AppID]; ok {
			out.created[s.Name] = at
		}
		if store.IsReservedPipelineOwner(s.Name) || !canRead(s.Name) {
			continue
		}
		out.visible = append(out.visible, s)
		if (projectID == "" || s.ProjectID == projectID) && (len(q.apps) == 0 || slices.Contains(q.apps, s.Name)) {
			out.apps = append(out.apps, s.Name)
		}
	}
	return out, nil
}

// appCreationTimes maps an app id to when it was created.
func (rt *Router) appCreationTimes(ctx context.Context) (map[string]time.Time, error) {
	lister, ok := rt.apps.(interface {
		ListApps(ctx context.Context) ([]store.App, error)
	})
	if !ok {
		return nil, nil
	}
	apps, err := lister.ListApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app groups: %w", err)
	}
	out := make(map[string]time.Time, len(apps))
	for _, a := range apps {
		if at, err := time.Parse(time.RFC3339Nano, a.CreatedAt); err == nil {
			out[a.ID] = at
		}
	}
	return out, nil
}

// fleetErrorIssues reads at most limit issues of the scoped apps, and reports whether more exist.
// Errors are keyed by app name, so rows older than the app are left out.
func fleetErrorIssues(ctx context.Context, st fleetErrorStore, apps []string, created map[string]time.Time, q errorFleetQuery, limit int) ([]errorFleetItem, bool, error) {
	ids := make([]string, len(apps))
	for i, a := range apps {
		ids[i] = errorResourcePrefix + a
	}
	rows, err := st.ListFleetErrorIssues(ctx, telemetry.FleetErrorFilter{
		ResourceIDs: ids, Status: q.status, Since: q.since, OnlyNew: q.onlyNew, OnlyReturned: q.onlyReturned,
		Text: q.text, Limit: limit + 1,
	})
	if err != nil {
		return nil, false, err
	}
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	out := make([]errorFleetItem, 0, len(rows))
	for _, row := range rows {
		app := strings.TrimPrefix(row.ResourceID, errorResourcePrefix)
		if at, ok := created[app]; ok && row.LastSeenNs < at.UnixNano() {
			continue
		}
		out = append(out, errorFleetItem{App: app, ErrorIssue: row.ErrorIssue})
	}
	return out, truncated, nil
}

func (rt *Router) fleetErrorStoreOr501(w http.ResponseWriter) (fleetErrorStore, bool) {
	st, ok := rt.errTrack.store.(fleetErrorStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "error storage is not configured on this control plane")
		return nil, false
	}
	return st, true
}

// handleListFleetErrors lists the errors of every app the caller can read.
func (rt *Router) handleListFleetErrors(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.fleetErrorStoreOr501(w)
	if !ok {
		return
	}
	q, ok := rt.parseErrorFleetQuery(w, r, telemetry.ErrorStatusOpen)
	if !ok {
		return
	}
	limit := rt.errorFleetLimit(r.Context(), runtimesettings.KeyErrorsFleetListLimit)
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = min(n, limit)
	}
	scope, err := rt.errorFleetScope(r, q)
	if err != nil {
		rt.internalError(w, "api: list errors of all apps: scope", err)
		return
	}
	items, truncated, err := fleetErrorIssues(r.Context(), st, scope.apps, scope.created, q, limit)
	if err != nil {
		rt.internalError(w, "api: list errors of all apps", err)
		return
	}
	writeJSON(w, http.StatusOK, errorFleetList{Issues: items, Truncated: truncated})
}

// handleErrorCauses groups the errors of all readable apps by their likely cause.
func (rt *Router) handleErrorCauses(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.fleetErrorStoreOr501(w)
	if !ok {
		return
	}
	q, ok := rt.parseErrorFleetQuery(w, r, telemetry.ErrorStatusOpen)
	if !ok {
		return
	}
	out, _, err := rt.errorCauses(r, st, q, rt.errorFleetSeconds(r.Context(), runtimesettings.KeyErrorsCauseCacheSeconds))
	if err != nil {
		rt.internalError(w, "api: error causes", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) errorFleetSeconds(ctx context.Context, key string) time.Duration {
	return time.Duration(rt.errorFleetLimit(ctx, key)) * time.Second
}

// errorCauses groups the caller's errors and returns the errors it read. The
// access check runs every time; only the grouping is reused for up to maxAge.
func (rt *Router) errorCauses(r *http.Request, st fleetErrorStore, q errorFleetQuery, maxAge time.Duration) (errorCauseList, []errorFleetItem, error) {
	ctx := r.Context()
	empty := errorCauseList{Causes: []errorCauseResource{}}
	scope, err := rt.errorFleetScope(r, q)
	if err != nil {
		return empty, nil, err
	}
	deps, err := rt.errorDependencies(r, scope.visible)
	if err != nil {
		return empty, nil, err
	}
	// The window moves with the clock, so the key holds its length.
	key, err := errorCauseKey(scope.apps, scope.created, deps, q.status, q.text, q.onlyNew, q.onlyReturned,
		time.Since(q.since).Round(time.Minute))
	if err != nil {
		return empty, nil, err
	}
	load := func(ctx context.Context) (errorCauseResult, error) {
		return rt.groupErrors(ctx, st, scope, deps, q)
	}
	var res errorCauseResult
	// Free text and chosen windows are unbounded, so only the fixed views are kept.
	if q.text != "" || q.customSince {
		res, err = load(ctx)
	} else {
		res, err = rt.errTrack.causes.do(ctx, key, maxAge, load)
	}
	if err != nil {
		return empty, nil, err
	}
	return res.list, res.items, nil
}

func (rt *Router) groupErrors(ctx context.Context, st fleetErrorStore, scope errorFleetScope, deps []errorcause.Dependency, q errorFleetQuery) (errorCauseResult, error) {
	out := errorCauseResult{list: errorCauseList{
		Causes:    []errorCauseResource{},
		MaxChange: rt.errorFleetLimit(ctx, runtimesettings.KeyErrorsFleetStatusMaxItems),
	}}
	items, truncated, err := fleetErrorIssues(ctx, st, scope.apps, scope.created, q, rt.errorFleetLimit(ctx, runtimesettings.KeyErrorsFleetScanLimit))
	if err != nil {
		return out, err
	}
	out.items, out.list.Truncated = items, truncated
	if len(items) == 0 {
		return out, nil
	}
	in := errorcause.Input{
		Window:       time.Duration(rt.errorFleetLimit(ctx, runtimesettings.KeyErrorsCauseWindowMinutes)) * time.Minute,
		DeployWindow: time.Duration(rt.errorFleetLimit(ctx, runtimesettings.KeyErrorsCauseDeployAfterMinutes)) * time.Minute,
		Repos:        map[string]string{},
		Dependencies: deps,
	}
	byKey := map[string]errorFleetItem{}
	hasErrors := map[string]bool{}
	for _, it := range items {
		byKey[it.App+"/"+it.Fingerprint] = it
		hasErrors[it.App] = true
		in.Issues = append(in.Issues, errorcause.Issue{
			App: it.App, Fingerprint: it.Fingerprint, Title: it.Title, FirstSeen: time.Unix(0, it.FirstSeenNs),
		})
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: error causes: read git sources failed", slog.String("error", err.Error()))
		out.list.Incomplete = true
	}
	for _, s := range sources {
		if hasErrors[s.ServiceName] && s.RepoURL != "" {
			in.Repos[s.ServiceName] = strings.TrimSuffix(strings.TrimRight(strings.ToLower(s.RepoURL), "/"), ".git")
		}
	}
	for app := range hasErrors {
		deploys, err := rt.errorDeploys(ctx, app, scope.created[app])
		if err != nil {
			rt.logger.Warn("api: error causes: read deploys failed", slog.String("name", app), slog.String("error", err.Error()))
			out.list.Incomplete = true
			continue
		}
		in.Deploys = append(in.Deploys, deploys...)
	}
	for _, c := range errorcause.Find(in) {
		out.list.Causes = append(out.list.Causes, errorCauseView(c, byKey))
	}
	return out, nil
}

// errorDependencies lists only what the caller may read, so a hidden name is never matched or shown.
func (rt *Router) errorDependencies(r *http.Request, apps []store.DesiredService) ([]errorcause.Dependency, error) {
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, fmt.Errorf("resolve database visibility: %w", err)
	}
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	var out []errorcause.Dependency
	for _, d := range dbs {
		if canSee(d.Name) {
			out = append(out, errorcause.Dependency{Kind: errorcause.DependencyDatabase, Name: d.Name,
				Hosts: []string{database.ContainerName(d.Name), application.DatabaseHost(d.Name, rt.meshZone)}})
		}
	}
	for i := range apps {
		d := errorcause.Dependency{Kind: errorcause.DependencyApp, Name: apps[i].Name}
		// The bare name is matched by rule; only the mesh name is a host of its own.
		if rt.meshZone != "" {
			d.Hosts = []string{strings.ToLower(d.Name) + "." + rt.meshZone}
		}
		out = append(out, d)
	}
	return out, nil
}

// errorDeploys lists the recent builds that served app since it was created, oldest first.
// A deploy gets no previous one, so no rollback, when that one failed its
// watch or the newest attempt is already an automatic rollback.
func (rt *Router) errorDeploys(ctx context.Context, app string, created time.Time) ([]errorcause.Deploy, error) {
	builds, ok := rt.deployAttempts.(deployBuildStore)
	if !ok {
		return nil, errors.New("api: deploy history is not available")
	}
	limit := rt.errorFleetLimit(ctx, runtimesettings.KeyErrorsCauseDeployHistory)
	attempts, err := builds.ListDeployBuilds(ctx, app, limit)
	if err != nil {
		return nil, err
	}
	tripped, err := rt.watchFailed(ctx, attempts)
	if err != nil {
		return nil, fmt.Errorf("list gate events: %w", err)
	}
	rolledBack := len(attempts) > 0 && attempts[0].Source == store.DeployAttemptSourceAutoRollback
	releases := liveReleases(attempts, time.Now().UTC(), tripped)
	if len(releases) > 0 {
		opened := releases[len(releases)-1].release.DeployID
		rolledBack = rolledBack || slices.ContainsFunc(attempts, func(a store.DeployAttempt) bool {
			return a.ID == opened && a.Source == store.DeployAttemptSourceAutoRollback
		})
	}
	// With a cut off history the first release may be a restart of an older one.
	cut := len(attempts) == limit
	out := make([]errorcause.Deploy, 0, len(releases))
	for i, rel := range releases {
		if rel.release.From.Before(created) || (cut && i == 0) {
			continue
		}
		d := errorcause.Deploy{App: app, ID: rel.release.DeployID, Live: rel.release.From, Latest: i == len(releases)-1}
		if i > 0 && !rolledBack && !releases[i-1].release.From.Before(created) &&
			!slices.ContainsFunc(releases[i-1].attempts, func(id string) bool { return tripped[id] }) {
			prev := releases[i-1].release
			d.PreviousID, d.PreviousLabel = prev.DeployID, shortSHA(prev.CommitSHA)
			if d.PreviousLabel == "" {
				d.PreviousLabel = prev.DeployID
			}
		}
		out = append(out, d)
	}
	return out, nil
}

var errorCauseReasons = map[string]string{
	errorcause.KindDependency: "Each error names %s and they first appeared close together.",
	errorcause.KindDeploy:     "These errors first appeared right after a deploy of %s.",
	errorcause.KindRepository: "The same error appears in several apps built from one repository.",
}

func errorCauseView(c errorcause.Cause, byKey map[string]errorFleetItem) errorCauseResource {
	out := errorCauseResource{
		ID: c.ID, Kind: c.Kind, SubjectKind: c.SubjectKind, Subject: c.Subject, Reason: errorCauseReasons[c.Kind],
		SinceNs: c.Since.UnixNano(), UntilNs: c.Until.UnixNano(), Apps: []string{}, Issues: []errorFleetItem{},
	}
	if c.Subject != "" {
		out.Reason = fmt.Sprintf(out.Reason, c.Subject)
	}
	for _, m := range c.Members {
		it := byKey[m.App+"/"+m.Fingerprint]
		out.Issues = append(out.Issues, it)
		out.Events += it.Count
		if !slices.Contains(out.Apps, m.App) {
			out.Apps = append(out.Apps, m.App)
		}
	}
	slices.Sort(out.Apps)
	if d := c.Deploy; d != nil {
		out.latestDeploy = d.Latest
		// Rolling back an older release would not undo the newest one.
		if d.Latest && d.PreviousID != "" {
			out.Rollback = &errorCauseRollback{App: d.App, DeployID: d.ID, PreviousID: d.PreviousID, PreviousLabel: d.PreviousLabel}
		}
	}
	return out
}
