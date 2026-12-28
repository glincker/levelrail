package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const appListMaxLimit = 500

var errNoFilteredList = errors.New("api: app store does not support filtered listing")

var errListDatasetUnavailable = errors.New("api: list dataset unavailable")

// appFilterStore is the optional filtered-list surface; *store.DB has it.
type appFilterStore interface {
	ListDesiredServicesFiltered(ctx context.Context, f store.AppListFilter) ([]store.DesiredService, int, error)
	ListAppNamesFiltered(ctx context.Context, f store.AppListFilter) ([]string, error)
}

// appHeadStore is the optional light-projection surface; *store.DB has it.
type appHeadStore interface {
	ListServiceHeads(ctx context.Context, f store.AppListFilter) ([]store.DesiredService, error)
}

// listAppHeads returns services with only the fields status bucketing,
// summaries and coverage need, falling back to the full load for stores
// without the projection.
func listAppHeads(ctx context.Context, apps any, f store.AppListFilter) ([]store.DesiredService, error) {
	if hs, ok := apps.(appHeadStore); ok {
		return hs.ListServiceHeads(ctx, f)
	}
	if fs, ok := apps.(appFilterStore); ok {
		svcs, _, err := fs.ListDesiredServicesFiltered(ctx, f)
		return svcs, err
	}
	return nil, errNoFilteredList
}

// appCursorPrefix tags the opaque next_cursor so a cursor from another list is rejected.
const appCursorPrefix = "app:"

func encodeAppCursor(name string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(appCursorPrefix + name))
}

func decodeAppCursor(c string) (string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || !strings.HasPrefix(string(raw), appCursorPrefix) || len(raw) == len(appCursorPrefix) {
		return "", false
	}
	return strings.TrimPrefix(string(raw), appCursorPrefix), true
}

// afterNames keeps the part of a rank-ordered name list that follows the
// cursor app, so a page resumes in place even when apps came or went.
func afterNames(names []string, cursor string) []string {
	if cursor == "" {
		return names
	}
	for i, n := range names {
		if n == cursor {
			return names[i+1:]
		}
	}
	return nil
}

func parseAppListFilter(r *http.Request) store.AppListFilter {
	q := r.URL.Query()
	f := store.AppListFilter{
		Query:     q.Get("q"),
		ProjectID: q.Get("project"),
	}
	var envs []string
	for _, raw := range q["environment"] {
		for _, e := range strings.Split(raw, ",") {
			if e = strings.TrimSpace(e); e != "" {
				envs = append(envs, e)
			}
		}
	}
	if len(envs) == 1 {
		f.Environment = envs[0]
	} else {
		f.Environments = envs
	}
	f.AnyTag = q.Get("tag_match") == "any"
	seen := map[string]bool{}
	for _, raw := range q["tag"] {
		for _, t := range strings.Split(raw, ",") {
			t = strings.ToLower(strings.TrimSpace(t))
			if t != "" && !seen[t] {
				seen[t] = true
				f.Tags = append(f.Tags, t)
			}
		}
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		f.Limit = min(n, ctxListMaxLimit(r.Context()))
	}
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n > 0 {
		f.Offset = n
	}
	if c := strings.TrimSpace(q.Get("cursor")); c != "" {
		if name, ok := decodeAppCursor(c); ok {
			f.AfterName, f.Offset = name, 0
		}
	}
	return f
}

// callerAppVisibility returns a per-app read predicate and whether the
// caller has any IAM policies at all (none means every app is visible
// to a caller holding the base read ability, so DB paging is exact).
func (rt *Router) callerAppVisibility(r *http.Request) (canRead func(string) bool, filtered bool, err error) {
	return rt.callerAppAccess(r, AbilityRead)
}

// callerAppAccess is callerAppVisibility for any ability, so a deploy-only
// route keeps the stack member rule without demanding read.
func (rt *Router) callerAppAccess(r *http.Request, ability string) (canRead func(string) bool, filtered bool, err error) {
	// The worker has no stored principal: it sees exactly the apps of its own project.
	if sc, ok := systemCallerFrom(r.Context()); ok {
		return func(app string) bool { return sc.apps[app] }, true, nil
	}
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		return nil, false, err
	}
	canRead = rt.authorizeAppAccess(r.Context(), abilities, policies, scope, ability)
	return canRead, len(policies) > 0 || scope.restricted(), nil
}

// authorizeAppAccess is the per-app predicate for an already resolved principal.
func (rt *Router) authorizeAppAccess(ctx context.Context, abilities []string, policies []store.Policy, scope *resourceScope, ability string) func(string) bool {
	canRead := func(app string) bool {
		return scope.authorize(abilities, policies, ability, resourcePrefixApp, app)
	}
	if scope.teams != nil && rt.teamDB() != nil {
		canRead = rt.composeAwareRead(ctx, scope, canRead, func(stack, member string) bool {
			return scope.authorizeAsMember(abilities, policies, ability, resourcePrefixApp, stack, member)
		})
	}
	return canRead
}

type serviceMembershipStore interface {
	ListServiceMembership(ctx context.Context) ([]store.ServiceMember, error)
}

// serviceMembership lists every service's name and app, without full rows when the store can.
func (rt *Router) serviceMembership(ctx context.Context) ([]store.ServiceMember, error) {
	if s, ok := rt.apps.(serviceMembershipStore); ok {
		return s.ListServiceMembership(ctx)
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]store.ServiceMember, len(svcs))
	for i := range svcs {
		out[i] = store.ServiceMember{Name: svcs[i].Name, AppID: svcs[i].AppID}
	}
	return out, nil
}

type serviceNameStore interface {
	ListServiceNamesByApp(ctx context.Context, appID string) ([]string, error)
}

// appServiceNames lists the services sharing an app row, without full rows when the store can.
func (rt *Router) appServiceNames(ctx context.Context, appID string) ([]string, error) {
	if s, ok := rt.appGroups.(serviceNameStore); ok {
		return s.ListServiceNamesByApp(ctx, appID)
	}
	svcs, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(svcs))
	for i := range svcs {
		out[i] = svcs[i].Name
	}
	return out, nil
}

// composeMemberNames is composeMembers by name only.
func (rt *Router) composeMemberNames(ctx context.Context, appID string) ([]string, error) {
	if rt.appGroups == nil {
		return nil, store.ErrServiceNotFound
	}
	names, err := rt.appServiceNames(ctx, appID)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 || names[0] == appID {
		return nil, store.ErrServiceNotFound
	}
	return names, nil
}

// composeAwareRead shows a compose app's records (approvals, attempts) only to a
// caller who can read every member; unlisted members keep the instance only default.
func (rt *Router) composeAwareRead(ctx context.Context, scope *resourceScope, canRead func(string) bool, asMember func(stack, member string) bool) func(string) bool {
	var mu sync.Mutex
	memo := map[string]bool{}
	// One listing answers the sharing check for every app instead of a query each.
	var once sync.Once
	var sharing map[string][]string
	var sharingErr error
	loadSharing := func() {
		svcs, err := rt.serviceMembership(ctx)
		if err != nil {
			sharingErr = err
			return
		}
		// A retained deploy copy inherits the app's AppID but is not a member of it.
		copies, err := rt.retainedDeployServicesStrict(ctx)
		if err != nil {
			sharingErr = err
			return
		}
		sharing = map[string][]string{}
		for _, sv := range svcs {
			if copies[sv.Name] {
				continue
			}
			if sv.AppID != "" && sv.AppID != sv.Name {
				sharing[sv.AppID] = append(sharing[sv.AppID], sv.Name)
			}
		}
	}
	return func(app string) bool {
		if scope.owner(resourcePrefixApp, app) != nil {
			if !canRead(app) {
				return false
			}
			once.Do(loadSharing)
			if sharingErr != nil {
				return false
			}
			for _, m := range sharing[app] {
				if !asMember(app, m) {
					return false
				}
			}
			return true
		}
		mu.Lock()
		v, ok := memo[app]
		mu.Unlock()
		if ok {
			return v
		}
		members, err := rt.composeMemberNames(ctx, app)
		v = err == nil || canRead(app)
		for _, m := range members {
			v = v && asMember(app, m)
		}
		mu.Lock()
		memo[app] = v
		mu.Unlock()
		return v
	}
}

// otherMembersReadable covers a service that took a stack's name: the other
// services sharing its app row must be readable too. A lookup error fails closed.
func (rt *Router) otherMembersReadable(ctx context.Context, app string, asMember func(stack, member string) bool) bool {
	if rt.appGroups == nil {
		return true
	}
	members, err := rt.appServiceNames(ctx, app)
	if err != nil {
		return false
	}
	for _, m := range members {
		if m != app && !asMember(app, m) {
			return false
		}
	}
	return true
}

// X-Total-Count is the match count before paging; without limit the full filtered set is returned.
func (rt *Router) handleListApps(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(withMeshPathMemo(r.Context()))
	fs, ok := rt.apps.(appFilterStore)
	if !ok {
		rt.internalError(w, "api: list apps: store lacks filtered listing", errNoFilteredList)
		return
	}
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: list apps: resolve caller failed", err)
		return
	}
	if c := strings.TrimSpace(r.URL.Query().Get("cursor")); c != "" {
		if _, ok := decodeAppCursor(c); !ok {
			writeError(w, http.StatusBadRequest, "cursor is not valid")
			return
		}
	}
	f := parseAppListFilter(r)
	// Kept before the label and status filters narrow canRead: a preview's parent may not match them.
	canReadParent := canRead
	match, err := rt.labelFilter(r, store.LabelKindApp)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if match != nil {
		prev := canRead
		canRead, filtered = func(n string) bool { return prev(n) && match(n) }, true
	}
	if bucket := r.URL.Query().Get("status"); bucket != "" {
		canRead, filtered, err = rt.restrictToStatus(r, fs, f, bucket, canRead)
		if err != nil {
			rt.internalError(w, "api: list apps: status filter failed", err)
			return
		}
	}
	rank := rt.rankedAppOrder(r, fs, f)
	var (
		svcs  []store.DesiredService
		total int
	)
	if rank != nil {
		svcs, total, err = listRankedApps(r.Context(), fs, f, rank, canRead)
	} else if filtered {
		svcs, total, err = listVisibleAppsPaged(r.Context(), fs, f, canRead)
	} else {
		svcs, total, err = fs.ListDesiredServicesFiltered(r.Context(), f)
	}
	if err != nil {
		rt.internalError(w, "api: list apps failed", err)
		return
	}

	controllerNames := make([]string, len(svcs))
	appNames := make([]string, len(svcs))
	for i, s := range svcs {
		controllerNames[i] = applicationControllerName(s.Name)
		appNames[i] = s.Name
	}
	var (
		conditionsByController map[string][]reconcile.Condition
		tagsByApp              map[string][]store.Tag
		envNames               map[string]string
		envSettings            map[string]store.AppEnvSettings
		envSettingsOK          bool
		sleepRows              map[string]appListSleep
		placement              placementResolver
		owners                 stackOwners
		descriptions           map[string]string
		previews               map[string]previewCardResource
		jobs                   map[string]*jobSummary
		lastDeploy             map[string]time.Time
		targets                map[string]store.AppK8sTarget
		parents                map[string]appPreviewOfResource
	)
	ctx := r.Context()
	snap := rt.callerSnapshot(r)
	err = runBounded(rt.listLoadLimit(),
		func() (err error) {
			if conditionsByController, err = rt.deploys.GetConditionsForControllers(ctx, controllerNames); err != nil {
				return fmt.Errorf("batch load conditions: %w", err)
			}
			return nil
		},
		func() (err error) {
			if tagsByApp, err = rt.tags.ListTagsForApps(ctx, appNames); err != nil {
				return fmt.Errorf("batch load tags: %w", err)
			}
			return nil
		},
		func() error { envNames = rt.environmentNames(ctx, svcs); return nil },
		func() error {
			all, err := snapshotLoad(ctx, snap, "env_settings", func() (map[string]store.AppEnvSettings, error) {
				all, ok := rt.appOverridesForList(ctx)
				if !ok {
					return nil, errListDatasetUnavailable
				}
				return all, nil
			})
			// A failed load masks every value, so it is not an error for the list.
			envSettings, envSettingsOK = all, err == nil
			return nil
		},
		func() error {
			rows, err := snapshotLoad(ctx, snap, "sleep", func() ([]store.AppSleep, error) { return rt.appSleep.ListAppSleep(ctx) })
			if err == nil {
				sleepRows = sleepByApp(sleepRowsForApps(rows, appNames))
			}
			return nil
		},
		func() error {
			placement, _ = snapshotLoad(ctx, snap, "placement", func() (placementResolver, error) { return rt.placementResolverStrict(ctx) })
			return nil
		},
		func() error {
			owners, _ = snapshotLoad(ctx, snap, "stack_owners", func() (stackOwners, error) { return rt.loadStackOwnersStrict(ctx) })
			return nil
		},
		func() error {
			descriptions, _ = snapshotLoad(ctx, snap, "descriptions", func() (map[string]string, error) { return rt.appDescriptionsStrict(ctx) })
			return nil
		},
		func() error { previews = rt.listPreviewCards(ctx, svcs); return nil },
		func() error { parents = rt.previewParentIndex(ctx, snap); return nil },
		func() error {
			jobs, _ = snapshotLoad(ctx, snap, "jobs", func() (map[string]*jobSummary, error) { return rt.jobsByAppStrict(ctx, time.Now()) })
			return nil
		},
		func() error {
			if src, ok := rt.deployAttempts.(latestDeployActivitySource); ok {
				lastDeploy, _ = snapshotLoad(ctx, snap, "last_deploy", func() (map[string]time.Time, error) { return src.LatestDeployActivity(ctx) })
			}
			return nil
		},
		func() error {
			targets, _ = snapshotLoad(ctx, snap, "k8s_targets", func() (map[string]store.AppK8sTarget, error) { return rt.appK8sTargetsStrict(ctx) })
			return nil
		},
	)
	if err != nil {
		rt.internalError(w, "api: list apps: batch load failed", err)
		return
	}
	kinds := make(map[string]string, len(svcs))
	for _, s := range svcs {
		kinds[s.Name], _ = classifyApp(kindInputFor(s, jobs[s.Name] != nil))
	}
	// Database size comes from the viewer's catalog read, so it needs the viewer's ability.
	canDBSize := false
	for _, k := range kinds {
		if k == appKindDatabase {
			canDBSize = rt.callerHasAbility(r, AbilityReadSensitive)
			break
		}
	}
	live := rt.liveSummarySignals(r.Context(), svcs, kinds, time.Now(), canDBSize)
	out := make([]appListResource, 0, len(svcs))
	for _, s := range svcs {
		resource := toAppResourceRaw(s)
		resource.Target = targetResource(targets, s.Name)
		placement.stampApp(&resource)
		redactListedApp(&resource, s, envSettings, envSettingsOK)
		resource.Tags = tagNamesFromStoreTags(tagsByApp[s.Name])
		conditions := conditionsByController[applicationControllerName(s.Name)]
		if cond := rt.crossNodeIngressAppCondition(r.Context(), s); cond != nil {
			conditions = append(conditions, *cond)
		}
		item := appListResource{
			appResource:     resource,
			Status:          withCause(withSleepStatus(summarizeAppConditions(conditions), sleepRows[s.Name].Sleeping)),
			EnvironmentName: envNames[s.EnvironmentID],
			ManagedByStack:  owners.of("App", "App/"+s.Name),
			Description:     descriptions[s.Name],
			PreviewOf:       previewOf(parents, s, canReadParent),
		}
		if sl, ok := sleepRows[s.Name]; ok {
			item.Sleep = &sl
		}
		if pc, ok := previews[s.Name]; ok {
			item.Preview = &pc
		}
		js := jobs[s.Name]
		item.AppKind, item.KindSource = classifyApp(kindInputFor(s, js != nil))
		var deployedAt *time.Time
		if t, ok := lastDeploy[s.Name]; ok {
			deployedAt = &t
		}
		item.Summary = buildAppSummary(item.AppKind, s, conditions, deployedAt, js)
		applyLiveSignals(item.Summary, live[s.Name])
		if item.Summary != nil && !canDBSize {
			item.Summary.DBSizeBytes = nil
		}
		out = append(out, item)
	}
	rt.applyRolloutStates(r.Context(), out, svcs, conditionsByController)
	if err := rt.redactProductionApps(r, out); err != nil {
		rt.internalError(w, "api: list apps: place agent listing failed", err)
		return
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	// More rows remain when this page did not reach the end of the match set.
	if f.Limit > 0 && len(svcs) > 0 && f.Offset+len(svcs) < total {
		w.Header().Set(nextCursorHeader, encodeAppCursor(svcs[len(svcs)-1].Name))
	}
	writeJSON(w, http.StatusOK, out)
}

// listVisibleAppsPaged gates names before loading rows, so a scoped caller
// decodes one page of services instead of every app; canRead stays the
// only authorization decision and is re-applied to the loaded page.
func listVisibleAppsPaged(ctx context.Context, fs appFilterStore, f store.AppListFilter, canRead func(string) bool) ([]store.DesiredService, int, error) {
	nf := f
	nf.Limit, nf.Offset = 0, 0
	names, err := fs.ListAppNamesFiltered(ctx, nf)
	if err != nil {
		return nil, 0, err
	}
	visible := make([]string, 0, len(names))
	for _, n := range names {
		if canRead(n) {
			visible = append(visible, n)
		}
	}
	page := pageSlice(visible, f.Limit, f.Offset)
	if len(page) == 0 {
		return nil, len(visible), nil
	}
	nf.Names = page
	svcs, _, err := fs.ListDesiredServicesFiltered(ctx, nf)
	if err != nil {
		return nil, 0, err
	}
	out := svcs[:0]
	for _, s := range svcs {
		if canRead(s.Name) {
			out = append(out, s)
		}
	}
	return out, len(visible), nil
}

func pageSlice[T any](in []T, limit, offset int) []T {
	if offset >= len(in) {
		return nil
	}
	in = in[offset:]
	if limit > 0 && limit < len(in) {
		in = in[:limit]
	}
	return in
}

// environmentNames maps environment IDs used by svcs to their names,
// via one batched GetEnvironmentsByIDs call instead of a GetEnvironment
// call per distinct environment (the N+1 handleListApps used to make).
func (rt *Router) environmentNames(ctx context.Context, svcs []store.DesiredService) map[string]string {
	seen := map[string]bool{}
	ids := make([]string, 0, len(svcs))
	for _, s := range svcs {
		if s.EnvironmentID == "" || seen[s.EnvironmentID] {
			continue
		}
		seen[s.EnvironmentID] = true
		ids = append(ids, s.EnvironmentID)
	}
	envs, err := rt.environments.GetEnvironmentsByIDs(ctx, ids)
	if err != nil {
		return map[string]string{}
	}
	out := make(map[string]string, len(envs))
	for id, env := range envs {
		out[id] = env.Name
	}
	return out
}

type appsSummaryResource struct {
	Total         int            `json:"total"`
	Running       int            `json:"running"`
	Failing       int            `json:"failing"`
	Deploying     int            `json:"deploying"`
	Stopped       int            `json:"stopped"`
	Asleep        int            `json:"asleep"`
	Attention     int            `json:"attention"`
	ByEnvironment map[string]int `json:"by_environment"`
}

// visibleServices keeps the readable rows without copying when all are readable, the common
// root case; an unsized append of wide rows used to dominate apps summary allocations.
func visibleServices(svcs []store.DesiredService, canRead func(string) bool) []store.DesiredService {
	n := 0
	for i := range svcs {
		if canRead(svcs[i].Name) {
			n++
		}
	}
	if n == len(svcs) {
		return svcs
	}
	out := make([]store.DesiredService, 0, n)
	for i := range svcs {
		if canRead(svcs[i].Name) {
			out = append(out, svcs[i])
		}
	}
	return out
}

// handleAppsSummary handles GET /api/v1/apps-summary: status and environment
// counts over the same filters and visibility as the list, so a dashboard
// can show tiles without downloading every app.
func (rt *Router) handleAppsSummary(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(withMeshPathMemo(r.Context()))
	fs, ok := rt.apps.(appFilterStore)
	if !ok {
		rt.internalError(w, "api: apps summary: store lacks filtered listing", errNoFilteredList)
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: apps summary: resolve caller failed", err)
		return
	}
	f := parseAppListFilter(r)
	f.Limit, f.Offset, f.AfterName = 0, 0, ""
	svcs, err := rt.snapshotAppHeads(r, fs, f)
	if err != nil {
		rt.internalError(w, "api: apps summary failed", err)
		return
	}
	visible := visibleServices(svcs, canRead)
	buckets, err := rt.cachedAppStatusBuckets(r.Context(), visible)
	if err != nil {
		rt.internalError(w, "api: apps summary: batch load conditions failed", err)
		return
	}
	envNames := rt.environmentNames(r.Context(), visible)
	sum := appsSummaryResource{Total: len(visible), ByEnvironment: map[string]int{}}
	for _, s := range visible {
		switch buckets[s.Name] {
		case appBucketRunning:
			sum.Running++
		case appBucketFailing:
			sum.Failing++
		case appBucketStopped:
			sum.Stopped++
		case appBucketAsleep:
			sum.Asleep++
		default:
			sum.Deploying++
		}
		if name := envNames[s.EnvironmentID]; name != "" {
			sum.ByEnvironment[name]++
		}
	}
	sum.Attention = sum.Failing
	writeJSON(w, http.StatusOK, sum)
}
