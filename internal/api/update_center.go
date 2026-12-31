package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbupgrade"
	"github.com/glincker/levelrail/internal/nodeinsight"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/templateupgrade"
	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/kit/upgrade"
)

const (
	updateClassPlatform  = "platform"
	updateClassAgents    = "agents"
	updateClassOS        = "os"
	updateClassDatabases = "databases"
	updateClassImages    = "images"
	updateClassTemplates = "templates"

	updateStatusPending  = "pending"
	updateStatusUpToDate = "up_to_date"
	updateStatusUnknown  = "unknown"
	updateStatusNone     = "none"
	updateStatusNoAccess = "no_access"

	updateRiskLow     = "low"
	updateRiskMedium  = "medium"
	updateRiskHigh    = "high"
	updateRiskUnknown = "unknown"

	undoRestorePoint = "restore_point"
	undoBackup       = "backup"
	undoRedeploy     = "redeploy_previous"
	undoNone         = "none"
	undoUnknown      = "unknown"
)

type updateUndo struct {
	Kind string `json:"kind"`
	Note string `json:"note"`
}

type updateCenterItem struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Current string     `json:"current,omitempty"`
	Target  string     `json:"target,omitempty"`
	Risk    string     `json:"risk"`
	Detail  string     `json:"detail,omitempty"`
	Undo    updateUndo `json:"undo"`
	Link    string     `json:"link"`
	// Backup says whether a copy of what this update touches exists now.
	Backup updateBackup `json:"backup"`
	// CanApply is set when the caller may run the existing apply route for this item.
	CanApply bool `json:"can_apply,omitempty"`
	// Bulk marks an item "apply all low risk" may include; Skip says why it may not.
	Bulk bool   `json:"bulk,omitempty"`
	Skip string `json:"skip,omitempty"`
}

type updateCenterClass struct {
	Class   string             `json:"class"`
	Status  string             `json:"status"`
	Pending int                `json:"pending"`
	Unknown int                `json:"unknown"`
	Checked int                `json:"checked"`
	Risk    string             `json:"risk,omitempty"`
	Note    string             `json:"note,omitempty"`
	Link    string             `json:"link"`
	Items   []updateCenterItem `json:"items"`
	// CheckedAt is the oldest reading behind this class; absent when its data carries no time.
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

type updateCenterResource struct {
	Classes      []updateCenterClass `json:"classes"`
	PendingTotal int                 `json:"pending_total"`
	UnknownTotal int                 `json:"unknown_total"`
}

func newUpdateClass(class, link string) updateCenterClass {
	// ref: 65874966f174
	return updateCenterClass{Class: class, Link: link, Items: []updateCenterItem{}}
}

func (c *updateCenterClass) add(it updateCenterItem) {
	c.Items = append(c.Items, it)
	c.Checked++
}

// observed keeps the oldest data time, so a class never looks newer than its stalest reading.
func (c *updateCenterClass) observed(at *time.Time) {
	if at == nil || at.IsZero() {
		return
	}
	if c.CheckedAt == nil || at.Before(*c.CheckedAt) {
		t := at.UTC()
		c.CheckedAt = &t
	}
}

// finish derives counts, the worst risk and the status. Anything unknown keeps a class from reading as up to date.
func (c *updateCenterClass) finish() {
	if c.Status == updateStatusNoAccess {
		return
	}
	c.Pending = len(c.Items)
	rank := map[string]int{updateRiskLow: 1, updateRiskUnknown: 2, updateRiskMedium: 3, updateRiskHigh: 4}
	for _, it := range c.Items {
		if rank[it.Risk] > rank[c.Risk] {
			c.Risk = it.Risk
		}
	}
	switch {
	case c.Pending > 0:
		c.Status = updateStatusPending
	case c.Unknown > 0:
		c.Status = updateStatusUnknown
	case c.Checked == 0:
		c.Status = updateStatusNone
	default:
		c.Status = updateStatusUpToDate
	}
}

// handleUpdateCenter handles GET /api/v1/update-center: pending updates by class, read only.
// Each class applies its source route's gate and only reads what is already cached or stored.
func (rt *Router) handleUpdateCenter(w http.ResponseWriter, r *http.Request) {
	_, agent := rt.restrictedAgent(r)
	_, _, scope, err := rt.callerScope(r)
	if err != nil {
		rt.internalError(w, "api: update center: resolve scope", err)
		return
	}
	// Only the per app source route is open to tenants; the team gate refuses them the others.
	instance := scope.teams == nil || scope.teams.instance
	root := instance && !agent && rt.callerHasAbility(r, AbilityRoot)
	builders := []struct {
		class, link, source string
		allowed             bool
		build               func(*http.Request, *updateCenterClass) error
	}{
		{updateClassPlatform, "/settings/updates", "GET /api/v1/updates", instance, rt.updateCenterPlatform},
		{updateClassAgents, "/nodes", "GET /api/v1/nodes/version-skew", root, rt.updateCenterAgents},
		{updateClassOS, "/nodes", "GET /api/v1/nodes/{id}/patch-status", root, rt.updateCenterOS},
		{updateClassDatabases, "/databases", "GET /api/v1/databases/upgrade-summary", instance, rt.updateCenterDatabases},
		{updateClassImages, "/apps", "GET /api/v1/apps/{name}/auto-update", true, rt.updateCenterImages},
		{updateClassTemplates, "/apps", "GET /api/v1/template-upgrades", instance, rt.updateCenterTemplates},
	}
	out := updateCenterResource{Classes: make([]updateCenterClass, 0, len(builders))}
	for _, b := range builders {
		c := newUpdateClass(b.class, b.link)
		if !b.allowed || (agent && agentRefusedReads[b.source]) {
			c.Status, c.Note = updateStatusNoAccess, "your access does not include this class"
		} else if err := b.build(r, &c); err != nil {
			rt.logger.Warn("api: update center class failed", slog.String("class", b.class), slog.String("error", err.Error()))
			c = newUpdateClass(b.class, b.link)
			c.Unknown, c.Note = 1, "this class could not be read"
		}
		c.finish()
		out.PendingTotal += c.Pending
		out.UnknownTotal += c.Unknown
		out.Classes = append(out.Classes, c)
	}
	writeJSON(w, http.StatusOK, out)
}

// cachedRelease reads only what an earlier lookup cached; stale is true when it is old, expired or the latest refresh failed.
func (rt *Router) cachedRelease(channel string) (rel *upgrade.Release, assets []string, at *time.Time, stale bool) {
	if channel == upgrade.ChannelStable {
		g, ok := rt.updatesCache.stale()
		if !ok || g == nil {
			return nil, nil, nil, false
		}
		_, fresh := rt.updatesCache.fresh(updatesCacheTTL)
		return &upgrade.Release{Tag: g.TagName}, githubAssetNames(g), rt.updatesCache.fetchTime(), !fresh || rt.updatesCache.isFailing()
	}
	c, ok := rt.channelUpdatesCache.Stale(channel)
	if !ok || c == nil {
		return nil, nil, nil, false
	}
	_, fresh := rt.channelUpdatesCache.Fresh(updatesCacheTTL, channel)
	return c, c.AssetNames, rt.channelUpdatesCache.FetchedAt(channel), !fresh
}

func (rt *Router) updateCenterPlatform(r *http.Request, c *updateCenterClass) error {
	rel, assets, at, stale := rt.cachedRelease(rt.currentUpdateChannel(r.Context()))
	if rt.demo != nil || rel == nil || version.Version == "dev" {
		c.Unknown, c.Note = 1, "no release has been looked up yet, or this build cannot be compared"
		return nil
	}
	c.observed(at)
	available := upgrade.UpdateAvailable(version.Version, rel)
	if available && !rel.IsEdge() && releaseIncomplete(assets) {
		c.Unknown, c.Note = 1, releaseIncompleteNote
		return nil
	}
	if available && !rel.IsEdge() && rt.schemaRefusesRelease(r.Context(), rel.Tag, assets) {
		c.Unknown, c.Note = 1, "a newer release exists but this database cannot move to it; see the updates page"
		return nil
	}
	if !available {
		if stale {
			c.Unknown, c.Note = 1, "the last release lookup is out of date"
			return nil
		}
		c.Checked = 1
		return nil
	}
	undo := rt.platformUndo(r)
	c.add(updateCenterItem{
		ID: updateClassPlatform, Name: "control plane", Current: version.Version, Target: rel.Tag,
		Risk: updateRiskMedium, Undo: undo, Backup: restorePointBackup(undo), Link: c.Link,
		Skip: "the control plane is updated on its own",
	})
	return nil
}

// platformUndo names restore points only to callers who may list them.
func (rt *Router) platformUndo(r *http.Request) updateUndo {
	if _, agent := rt.restrictedAgent(r); agent || !rt.callerHasAbility(r, AbilityRoot) {
		return updateUndo{undoUnknown, "restore points are visible to root only"}
	}
	if rt.dataDir == "" || rt.selfUpgrade == nil {
		return updateUndo{undoNone, "restore points are not configured"}
	}
	pts, err := selfupgrade.NewRestorePoints(rt.dataDir).List()
	if err != nil {
		return updateUndo{undoUnknown, "restore points could not be read"}
	}
	if len(pts) == 0 {
		return updateUndo{undoNone, "no restore point exists yet"}
	}
	return updateUndo{undoRestorePoint, strconv.Itoa(len(pts)) + " restore point(s) exist; confirm one covers this version before upgrading"}
}

func (rt *Router) updateCenterAgents(r *http.Request, c *updateCenterClass) error {
	nodes, err := rt.nodes.ListNodes(r.Context())
	if err != nil {
		return err
	}
	in := make([]nodeinsight.NodeVersion, 0, len(nodes))
	for i := range nodes {
		n := nodes[i]
		if rt.isLocalNodeRecord(&n) {
			// The control plane's own node moves with the platform update.
			continue
		}
		c.observed(n.LastSeenAt)
		in = append(in, nodeinsight.NodeVersion{ID: n.ID, Name: n.Name, Version: n.AgentVersion,
			OS: orDefault(n.AgentOS, runtime.GOOS), Arch: orDefault(n.AgentArch, runtime.GOARCH),
			Online: n.Status == store.NodeStatusOnline, Schedulable: n.Schedulable})
	}
	canRoot, err := rt.authorizeRefPredicate(r, AbilityRoot)
	if err != nil {
		return err
	}
	for _, n := range nodeinsight.BuildSkew(version.Version, in).Nodes {
		switch {
		case n.NeedsUpdate:
			risk := updateRiskLow
			if !n.Online {
				risk = updateRiskMedium
			}
			apply, err := canRoot(nodeRef(n.ID))
			if err != nil {
				return err
			}
			c.add(updateCenterItem{ID: n.ID, Name: n.Name, Current: n.Version, Target: version.Version, Risk: risk, Detail: n.Class,
				CanApply: apply, Skip: "an agent update skips its maintenance window and hold, so start it on its own",
				Backup: updateBackup{State: backupStateNoData},
				Undo:   updateUndo{undoNone, "agent updates have no restore point"}, Link: "/nodes/" + url.PathEscape(n.ID)})
		case n.Class == nodeinsight.SkewUnknown:
			c.Unknown++
		default:
			c.Checked++
		}
	}
	return nil
}

// metricsReader reads one series, from the telemetry store or from a prefetched batch.
type metricsReader func(ctx context.Context, resourceID, metric string, from, to time.Time) ([]telemetry.Sample, error)

// patchMetricsID is the resource a node's patch samples are stored under.
func (rt *Router) patchMetricsID(nodeID string) string {
	if rt.isLocalGuardNode(nodeID) && rt.localNodeID != "" {
		nodeID = rt.localNodeID
	}
	return nodeResourceID(nodeID)
}

// prefetchPatchMetrics reads the patch series of every node in one batch; a source without batch reads is used as is.
func (rt *Router) prefetchPatchMetrics(ctx context.Context, nodes []store.Node) (metricsReader, error) {
	many, ok := rt.telemetry.(telemetry.ManyMetricsQuerier)
	if !ok {
		return rt.telemetry.QueryMetrics, nil
	}
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = rt.patchMetricsID(n.ID)
	}
	now := time.Now()
	samples, err := many.QueryMetricsMany(ctx, ids, []string{telemetry.MetricOSPatchesAvailable, telemetry.MetricOSSecurityPatchesAvailable}, now.Add(-osPatchLookback), now)
	if err != nil {
		return nil, err
	}
	series := map[[2]string][]telemetry.Sample{}
	for _, s := range samples {
		k := [2]string{s.ResourceID, s.Metric}
		series[k] = append(series[k], s)
	}
	for _, ss := range series {
		slices.SortStableFunc(ss, func(a, b telemetry.Sample) int { return a.Timestamp.Compare(b.Timestamp) })
	}
	return func(_ context.Context, id, metric string, _, _ time.Time) ([]telemetry.Sample, error) {
		return series[[2]string{id, metric}], nil
	}, nil
}

// latestPatchReading is the stored OS patch reading for a node, the same data GET .../patch-status serves.
func (rt *Router) latestPatchReading(ctx context.Context, nodeID string) (nodePatchStatusResponse, error) {
	return rt.patchReadingFrom(ctx, rt.telemetry.QueryMetrics, nodeID)
}

func (rt *Router) patchReadingFrom(ctx context.Context, read metricsReader, nodeID string) (nodePatchStatusResponse, error) {
	guardID, id := rt.guardKey(nodeID), rt.patchMetricsID(nodeID)
	now := time.Now()
	from := now.Add(-osPatchLookback)
	total, err := read(ctx, id, telemetry.MetricOSPatchesAvailable, from, now)
	if err != nil {
		return nodePatchStatusResponse{}, err
	}
	if len(total) == 0 {
		resp, _ := rt.patchStatusFromRun(guardID, time.Time{})
		return resp, nil
	}
	latest := total[len(total)-1]
	if resp, ok := rt.patchStatusFromRun(guardID, latest.Timestamp); ok {
		return resp, nil
	}
	security, err := read(ctx, id, telemetry.MetricOSSecurityPatchesAvailable, from, now)
	if err != nil {
		return nodePatchStatusResponse{}, err
	}
	resp := nodePatchStatusResponse{Checked: true, Total: int(latest.Value), CheckedAt: &latest.Timestamp}
	if len(security) > 0 {
		resp.Security = int(security[len(security)-1].Value)
	}
	return resp, nil
}

func (rt *Router) updateCenterOS(r *http.Request, c *updateCenterClass) error {
	if rt.telemetry == nil {
		c.Unknown, c.Note = 1, "telemetry is not configured, so OS patches are not collected"
		return nil
	}
	nodes, err := rt.nodes.ListNodes(r.Context())
	if err != nil {
		return err
	}
	hasLocal := false
	for i := range nodes {
		hasLocal = hasLocal || rt.isLocalNodeRecord(&nodes[i])
	}
	if !hasLocal {
		// A single host install may have no node record for itself.
		nodes = append(nodes, store.Node{ID: NodeGuardrailLocalID, Name: NodeGuardrailLocalID})
	}
	read, err := rt.prefetchPatchMetrics(r.Context(), nodes)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		st, err := rt.patchReadingFrom(r.Context(), read, n.ID)
		if err != nil {
			return err
		}
		if st.Checked {
			c.observed(st.CheckedAt)
		}
		switch {
		case !st.Checked:
			c.Unknown++
		case st.Total == 0:
			c.Checked++
		default:
			risk := updateRiskMedium
			if st.Security > 0 {
				risk = updateRiskHigh
			}
			c.add(updateCenterItem{ID: n.ID, Name: n.Name, Risk: risk, Backup: updateBackup{State: backupStateNo},
				Skip:   "OS packages are patched on their own",
				Detail: strconv.Itoa(st.Total) + " package update(s), " + strconv.Itoa(st.Security) + " security",
				Undo:   updateUndo{undoNone, "OS package updates cannot be undone from here"}, Link: "/nodes/" + url.PathEscape(n.ID)})
		}
	}
	return nil
}

func (rt *Router) updateCenterDatabases(r *http.Request, c *updateCenterClass) error {
	if rt.dbUpgrader == nil {
		c.Unknown, c.Note = 1, "database upgrade advice is not configured"
		return nil
	}
	sum, err := rt.upgradeSummary(r)
	if err != nil {
		return err
	}
	canWrite, err := rt.authorizeRefPredicate(r, AbilityWriteSensitive)
	if err != nil {
		return err
	}
	_, agent := rt.restrictedAgent(r)
	window := rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyAlertsDatabaseBackupWindow)
	for _, d := range sum.Items {
		eol := d.Support == dbupgrade.SupportEOL
		switch {
		case d.Available > 0 || d.Security || eol:
			risk := updateRiskMedium
			if d.Security || eol {
				risk = updateRiskHigh
			}
			it := updateCenterItem{ID: d.Database, Name: d.Database, Current: d.Engine + " " + d.Version, Risk: risk, Backup: rt.databaseBackupState(r.Context(), d.Database),
				Detail: strconv.Itoa(d.Available) + " newer version(s), support: " + d.Support,
				Undo:   updateUndo{undoBackup, "an upgrade run takes a backup first; restoring it loses later writes"},
				Link:   "/databases/" + url.PathEscape(d.Database)}
			// Agents never apply a database restart from this list.
			apply := false
			if !agent {
				if apply, err = canWrite(databaseRef(d.Database)); err != nil {
					return err
				}
			}
			rt.planDatabaseUpdate(r.Context(), &it, d.Security || eol, apply, window)
			c.add(it)
		case d.Support == dbupgrade.SupportUnknown:
			c.Unknown++
		default:
			c.Checked++
		}
	}
	return nil
}

func (rt *Router) updateCenterImages(r *http.Request, c *updateCenterClass) error {
	ctx := r.Context()
	allowed, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		return err
	}
	canDeploy, err := rt.authorizeRefPredicate(r, AbilityDeploy)
	if err != nil {
		return err
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return err
	}
	states, err := rt.imageAutoUpdates.ListImageAutoUpdates(ctx)
	if err != nil {
		return err
	}
	_, agent := rt.restrictedAgent(r)
	for _, a := range apps {
		if a.ImageIDRef != "" {
			continue
		}
		ok, err := allowed(appRef(a.Name))
		if err != nil {
			return err
		}
		if ok && agent {
			kind, err := rt.agentEnvironmentKind(ctx, "app", a.Name)
			if err != nil {
				return err
			}
			ok = kind != agentProductionEnvKind
		}
		if !ok {
			continue
		}
		// An app without a row reads as never checked.
		u := states[a.Name]
		c.observed(u.LastCheckedAt)
		switch {
		case u.LastCheckedAt == nil:
			c.Unknown++
		case u.LastResult == imageUpdateUpToDate || u.LastResult == imageUpdateRedeployed:
			c.Checked++
		case strings.HasPrefix(u.LastResult, "newer image found"):
			apply, err := canDeploy(appRef(a.Name))
			if err != nil {
				return err
			}
			c.add(updateCenterItem{ID: a.Name, Name: a.Name, Current: a.Image, Risk: updateRiskUnknown, Detail: u.LastResult,
				CanApply: apply, Backup: rt.volumeBackupState(ctx, []store.DesiredService{a}),
				Skip: "the risk of a newer image is unknown",
				Undo: updateUndo{undoRedeploy, "redeploy the previous image; volume data is not restored"},
				Link: "/apps/" + url.PathEscape(a.Name)})
		default:
			c.Unknown++
		}
	}
	return nil
}

func (rt *Router) updateCenterTemplates(r *http.Request, c *updateCenterClass) error {
	revs := rt.composeRevisionStore()
	if revs == nil {
		c.Unknown, c.Note = 1, "compose history is not available"
		return nil
	}
	allowed, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		return err
	}
	canDeploy, err := rt.authorizeRefPredicate(r, AbilityDeploy)
	if err != nil {
		return err
	}
	ids, err := revs.ListComposeApps(r.Context())
	if err != nil {
		return err
	}
	for _, id := range ids {
		ok, err := allowed(appRef(id))
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		latest, err := revs.GetComposeRevision(r.Context(), id, 0)
		if errors.Is(err, store.ErrComposeRevisionNotFound) || (err == nil && latest.TemplateID == "") {
			continue
		}
		st, e := rt.loadTemplateUpgrade(r, id)
		switch {
		case e != nil:
			c.Unknown++
		case !st.plan.HasChanges:
			c.Checked++
		default:
			it := templateUpdateItem(id, st.plan)
			apply, err := canDeploy(appRef(id))
			if err != nil {
				return err
			}
			it.CanApply = apply && len(st.plan.Blockers) == 0
			it.Backup = rt.appBackupState(r.Context(), id)
			switch {
			case len(st.plan.Blockers) > 0:
				it.Skip = "blocked: open the app to see why"
			case !apply:
				it.Skip = "your access cannot deploy this app"
			case !bulkEligible(st.plan):
				it.Skip = "not low risk: upgrade this app on its own"
			default:
				it.Bulk = true
			}
			c.add(it)
		}
	}
	return nil
}

func templateUpdateItem(id string, p templateupgrade.Plan) updateCenterItem {
	it := updateCenterItem{ID: id, Name: id, Current: p.FromVersion, Target: p.ToVersion, Risk: string(p.Risk),
		Undo: updateUndo{undoRedeploy, "a failed upgrade rolls the compose back; volume data is not restored"},
		Link: "/apps/" + url.PathEscape(id)}
	if len(p.Blockers) > 0 {
		it.Risk, it.Detail = updateRiskHigh, "blocked: open the app to see why"
	}
	return it
}
