package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// hubQueueStore is the read pool view of deploy attempts; *store.DB satisfies it.
type hubQueueStore interface {
	ListHubDeployAttempts(ctx context.Context, limit int) ([]store.DeployAttempt, error)
}

// hubQueuePipelineStore is the read pool view of pipeline runs; *store.DB satisfies it.
type hubQueuePipelineStore interface {
	ListHubActiveRuns(ctx context.Context, limit int) ([]store.HubRun, error)
	ListHubActiveJobs(ctx context.Context, runIDs []string) ([]store.HubJob, error)
}

var errNoHubQueueStore = errors.New("api: deploy attempt store lacks hub queue queries")

// Hub row kinds, states and blocker codes. Blockers are codes only, so no row can name another app.
const (
	hubqKindBuild       = "build"
	hubqKindDeploy      = "deploy"
	hubqKindPipelineRun = "pipeline_run"
	hubqKindPipelineJob = "pipeline_job"

	hubqStateRunning = "running"
	hubqStateWaiting = "waiting"

	hubqBlockSlot        = "slot"
	hubqBlockProjectSlot = "project_slot"
	hubqBlockMemory      = "memory_pressure"
	hubqBlockQueuePaused = "queue_paused"
	hubqBlockFreeze      = "freeze"
	hubqBlockApproval    = "approval"
	hubqBlockRunner      = "runner"
	hubqBlockAppBusy     = "app_busy"
	hubqBlockConcurrency = "concurrency"
	hubqBlockDependency  = "dependency"
	hubqBlockHeld        = "held"
	hubqBlockNodeOffline = "node_offline"
	hubqBlockStarting    = "starting"

	hubqMaxActiveRows = 500
	// hubqMaxScanRows bounds the scan for rows a scoped caller can see.
	hubqMaxScanRows     = 10 * hubqMaxActiveRows
	hubqControlPlane    = "control plane"
	hubqQueuedBehind    = "queued behind run"
	hubqCancelWait      = "waiting for cancelled run"
	hubqNodeWaitPrefix  = "waiting for a node"
	hubqQueueHoldPrefix = "Waiting: builds are"
)

var (
	hubqKinds    = []string{hubqKindBuild, hubqKindDeploy, hubqKindPipelineRun, hubqKindPipelineJob}
	hubqStates   = []string{hubqStateRunning, hubqStateWaiting}
	hubqBlockers = []string{
		hubqBlockSlot, hubqBlockProjectSlot, hubqBlockMemory, hubqBlockQueuePaused, hubqBlockFreeze, hubqBlockApproval,
		hubqBlockRunner, hubqBlockAppBusy, hubqBlockConcurrency, hubqBlockDependency, hubqBlockHeld, hubqBlockNodeOffline, hubqBlockStarting,
	}
)

type hubqBlocker struct {
	Code  string     `json:"code"`
	Until *time.Time `json:"until,omitempty"`
	// DeployID is the deploy of the same app this row waits behind.
	DeployID string `json:"deploy_id,omitempty"`
}

type hubqItem struct {
	ID         string       `json:"id"`
	Kind       string       `json:"kind"`
	State      string       `json:"state"`
	App        string       `json:"app"`
	ProjectID  string       `json:"project_id,omitempty"`
	Title      string       `json:"title,omitempty"`
	Blocker    *hubqBlocker `json:"blocker,omitempty"`
	Since      time.Time    `json:"since"`
	AgeSeconds int64        `json:"age_seconds"`
	RunnerID   string       `json:"runner_id,omitempty"`
	Runner     string       `json:"runner,omitempty"`
	DeployID   string       `json:"deploy_id,omitempty"`
	RunID      string       `json:"run_id,omitempty"`
	JobKey     string       `json:"job_key,omitempty"`
	CanCancel  bool         `json:"can_cancel"`
	// CancelPath is the existing cancel route for this row, empty when the caller cannot cancel it.
	CancelPath string `json:"cancel_path,omitempty"`
}

type hubqQueueResponse struct {
	GeneratedAt time.Time       `json:"generated_at"`
	QueueState  string          `json:"queue_state"`
	Slots       buildQueueSlots `json:"slots"`
	Running     int             `json:"running"`
	Waiting     int             `json:"waiting"`
	Blockers    map[string]int  `json:"blockers"`
	Items       []hubqItem      `json:"items"`
	Runners     []hubqRunner    `json:"runners"`
	// Truncated says more unfinished work exists than one response scans.
	Truncated bool `json:"truncated"`
}

type hubqFilter struct {
	app, kind, state, blocker, project string
}

func parseHubQueueFilter(q url.Values) (hubqFilter, error) {
	// ref: 1c78247ad953
	f := hubqFilter{app: q.Get("app"), kind: q.Get("kind"), state: q.Get("state"), blocker: q.Get("blocker"), project: q.Get("project")}
	for _, c := range []struct {
		name, v string
		allowed []string
	}{{"kind", f.kind, hubqKinds}, {"state", f.state, hubqStates}, {"blocker", f.blocker, hubqBlockers}} {
		if c.v != "" && !slices.Contains(c.allowed, c.v) {
			return f, fmt.Errorf("%s %q is not one of %s", c.name, c.v, strings.Join(c.allowed, ", "))
		}
	}
	return f, nil
}

func (f hubqFilter) matches(it hubqItem) bool {
	if (f.app != "" && f.app != it.App) || (f.kind != "" && f.kind != it.Kind) ||
		(f.project != "" && f.project != it.ProjectID) || (f.state != "" && f.state != it.State) {
		return false
	}
	return f.blocker == "" || (it.Blocker != nil && it.Blocker.Code == f.blocker)
}

// handleGetHubQueue handles GET /api/v1/hub/queue: unfinished builds, deploys and pipeline work with what blocks each.
func (rt *Router) handleGetHubQueue(w http.ResponseWriter, r *http.Request) {
	f, err := parseHubQueueFilter(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ds, ok := rt.deployAttempts.(hubQueueStore)
	if !ok {
		rt.internalError(w, "api: hub queue", errNoHubQueueStore)
		return
	}
	access, err := rt.hubQueueAccess(r)
	if err != nil {
		rt.internalError(w, "api: hub queue: resolve access failed", err)
		return
	}
	ctx, now := r.Context(), time.Now().UTC()
	st, _ := rt.buildQueueState(ctx)
	res := hubqQueueResponse{GeneratedAt: now, QueueState: st.State, Slots: rt.hubqSlots(ctx),
		Blockers: map[string]int{}, Items: []hubqItem{}}

	attempts, err := ds.ListHubDeployAttempts(ctx, hubqMaxScanRows+1)
	if err != nil {
		rt.internalError(w, "api: hub queue: list deploys failed", err)
		return
	}
	if len(attempts) > hubqMaxScanRows {
		attempts, res.Truncated = attempts[:hubqMaxScanRows], true
	}
	items := rt.hubqDeployItems(ctx, attempts, st, access.serviceProject)
	deployRows := len(items)
	var jobs []store.HubJob

	if ps, ok := rt.pipelineStore.(hubQueuePipelineStore); ok {
		runs, err := ps.ListHubActiveRuns(ctx, hubqMaxScanRows+1)
		if err != nil {
			rt.internalError(w, "api: hub queue: list runs failed", err)
			return
		}
		if len(runs) > hubqMaxScanRows {
			runs, res.Truncated = runs[:hubqMaxScanRows], true
		}
		runs, capped := visibleHubRuns(runs, access, f)
		res.Truncated = res.Truncated || capped
		ids := make([]string, len(runs))
		for i := range runs {
			ids[i] = runs[i].ID
		}
		if jobs, err = ps.ListHubActiveJobs(ctx, ids); err != nil {
			rt.internalError(w, "api: hub queue: list jobs failed", err)
			return
		}
		items = append(items, hubqPipelineItems(runs, jobs)...)
	}

	runners, names := rt.hubQueueRunners(ctx, jobs)
	res.Runners = runners
	shownDeploys := 0
	for i, it := range items {
		if !access.canSee(it.App) {
			continue
		}
		it.ProjectID = access.project(it.App)
		if !f.matches(it) {
			continue
		}
		if i < deployRows {
			if shownDeploys >= hubqMaxActiveRows {
				res.Truncated = true
				continue
			}
			shownDeploys++
		}
		it.AgeSeconds = max(int64(now.Sub(it.Since).Seconds()), 0)
		if it.Kind == hubqKindBuild || it.Kind == hubqKindPipelineJob {
			if it.State == hubqStateRunning || it.RunnerID != "" {
				it.Runner = names(it.RunnerID)
			}
		}
		if it.CancelPath != "" {
			if access.canCancel(it.App) {
				it.CanCancel = true
			} else {
				it.CancelPath = ""
			}
		}
		if it.State == hubqStateRunning {
			res.Running++
		} else {
			res.Waiting++
			if it.Blocker != nil {
				res.Blockers[it.Blocker.Code]++
			}
		}
		res.Items = append(res.Items, it)
	}
	sortHubItems(res.Items)

	writeJSON(w, http.StatusOK, res)
}

// visibleHubRuns keeps the runs the caller can see, applying the row cap after visibility.
func visibleHubRuns(runs []store.HubRun, access hubqAccess, f hubqFilter) ([]store.HubRun, bool) {
	out := make([]store.HubRun, 0, min(len(runs), hubqMaxActiveRows))
	for _, r := range runs {
		if (f.app != "" && f.app != r.AppName) || !access.canSee(r.AppName) ||
			(f.project != "" && f.project != access.project(r.AppName)) {
			continue
		}
		if len(out) == hubqMaxActiveRows {
			return out, true
		}
		out = append(out, r)
	}
	return out, false
}

// sortHubItems puts waiting rows first, longest waiting on top.
func sortHubItems(items []hubqItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].State != items[j].State {
			return items[i].State == hubqStateWaiting
		}
		return items[i].Since.Before(items[j].Since)
	})
}

func (rt *Router) hubqSlots(ctx context.Context) buildQueueSlots {
	var s buildQueueSlots
	nodes := 1
	if rt.buildLoad != nil {
		load := rt.buildLoad.Load()
		nodes = max(nodes, len(load))
		for _, l := range load {
			s.Used += l.Running
		}
	}
	s.Total = rt.buildLimitsView(ctx).Effective.MaxConcurrent * nodes
	return s
}

func deployCancelPath(app, id string) string {
	return "/api/v1/apps/" + url.PathEscape(app) + "/deploys/" + url.PathEscape(id) + "/cancel"
}

func attemptSince(a store.DeployAttempt) time.Time {
	if a.QueuedAt != nil && a.Status != store.DeployAttemptStatusRunning {
		return *a.QueuedAt
	}
	return a.StartedAt
}

// hubqDeployItems turns unfinished attempts and limiter builds into rows, before any visibility filter.
func (rt *Router) hubqDeployItems(ctx context.Context, attempts []store.DeployAttempt, st store.BuildQueueState, projectOf func(string) string) []hubqItem {
	var queued, running []store.DeployAttempt
	for _, a := range attempts {
		switch a.Status {
		case store.DeployAttemptStatusQueued:
			queued = append(queued, a)
		case store.DeployAttemptStatusRunning:
			running = append(running, a)
		}
	}
	active := rt.activeBuilds()
	used := make([]bool, len(active))
	building := map[string]bool{}
	for _, b := range active {
		if b.Phase == build.ActiveBuilding {
			building[b.App] = true
		}
	}
	match := func(a store.DeployAttempt) (build.ActiveBuild, bool) {
		for i, b := range active {
			if !used[i] && (b.AttemptID == a.ID || (b.AttemptID == "" && b.App == a.ServiceName)) {
				used[i] = true
				return b, true
			}
		}
		return build.ActiveBuild{}, false
	}
	freezes := map[string]deploy.FreezeStatus{}
	freeze := func(app string) deploy.FreezeStatus {
		s, ok := freezes[app]
		if !ok && rt.deploySafety != nil {
			if got, err := deploy.CheckFreeze(ctx, rt.deploySafety, app, time.Now()); err == nil {
				s = got
			}
			freezes[app] = s
		}
		return s
	}
	limit := rt.deployCap(ctx)
	projectLimit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployMaxConcurrentPerProject)
	runningApps := attemptApps(running)

	out := make([]hubqItem, 0, len(attempts))
	for _, a := range attempts {
		it := hubqItem{ID: a.ID, Kind: hubqKindBuild, State: hubqStateWaiting, App: a.ServiceName, DeployID: a.ID,
			Since: attemptSince(a), CancelPath: deployCancelPath(a.ServiceName, a.ID)}
		switch a.Status {
		case store.DeployAttemptStatusRunning:
			it.State = hubqStateRunning
			if b, ok := match(a); ok {
				it.RunnerID = b.Node
				it.State, it.Blocker = hubqActiveState(b)
			} else if _, held := build.PullWaiting(a.ID); held {
				it.Kind, it.State, it.Blocker = hubqKindDeploy, hubqStateWaiting, &hubqBlocker{Code: hubqBlockMemory}
			} else if !isBuildAttempt(a, building) {
				it.Kind = hubqKindDeploy
			}
		case store.DeployAttemptStatusQueued:
			frozen := freeze(a.ServiceName)
			isFrozen := frozen.Frozen && (!queuedFreezeExempt(a) || rt.emergencyLockedNow(ctx))
			full := limit > 0 && len(running) >= limit
			inFullProject := !full && projectFull(projectLimit, projectOf, a.ServiceName, runningApps)
			w := computeWait(a, append(sameApp(queued, a.ServiceName), sameApp(running, a.ServiceName)...), isFrozen, "", full || inFullProject)
			switch {
			case w.BlockedBy != "":
				it.Blocker = &hubqBlocker{Code: hubqBlockAppBusy, DeployID: w.BlockedBy}
			case st.State != store.BuildQueueRunning:
				it.Blocker = &hubqBlocker{Code: hubqBlockQueuePaused}
			case isFrozen:
				it.Blocker = freezeBlocker(frozen)
			case full:
				it.Blocker = &hubqBlocker{Code: hubqBlockSlot}
			case inFullProject:
				it.Blocker = &hubqBlocker{Code: hubqBlockProjectSlot}
			default:
				it.Blocker = &hubqBlocker{Code: hubqBlockStarting}
			}
		case store.DeployAttemptStatusHeld:
			it.Kind, it.Blocker = hubqKindDeploy, &hubqBlocker{Code: hubqBlockHeld}
			if wait := nodeWaitOf(a); wait != nil {
				until := wait.ExpiresAt
				it.Blocker = &hubqBlocker{Code: hubqBlockNodeOffline, Until: &until}
			} else if strings.HasPrefix(a.Reason, store.DeployReasonFrozen) {
				it.Blocker = freezeBlocker(freeze(a.ServiceName))
			}
		case store.DeployAttemptStatusAwaitingApproval:
			it.Kind, it.Blocker = hubqKindDeploy, &hubqBlocker{Code: hubqBlockApproval}
		}
		out = append(out, it)
	}
	// Builds the limiter tracks without a deploy attempt have nothing to cancel.
	for i, b := range active {
		if used[i] {
			continue
		}
		it := hubqItem{ID: "build:" + b.Tag, Kind: hubqKindBuild, App: b.App, RunnerID: b.Node, Since: b.QueuedAt}
		it.State, it.Blocker = hubqActiveState(b)
		if !b.StartedAt.IsZero() {
			it.Since = b.StartedAt
		}
		out = append(out, it)
	}
	return out
}

func freezeBlocker(s deploy.FreezeStatus) *hubqBlocker {
	b := &hubqBlocker{Code: hubqBlockFreeze}
	if s.Frozen && !s.Until.IsZero() {
		until := s.Until.UTC()
		b.Until = &until
	}
	return b
}

// hubqActiveState maps the limiter's phase to a row state and blocker.
func hubqActiveState(b build.ActiveBuild) (string, *hubqBlocker) {
	switch {
	case b.Phase == build.ActiveWaiting:
		return hubqStateWaiting, &hubqBlocker{Code: hubqBlockSlot}
	case b.Phase == build.ActiveHeld && strings.HasPrefix(b.WaitReason, hubqQueueHoldPrefix):
		return hubqStateWaiting, &hubqBlocker{Code: hubqBlockQueuePaused}
	case b.Phase == build.ActiveHeld && b.WaitReason != "":
		return hubqStateWaiting, &hubqBlocker{Code: hubqBlockMemory}
	}
	return hubqStateRunning, nil
}

func pipelineRunPath(app, runID string) string {
	return "/api/v1/apps/" + url.PathEscape(app) + "/pipeline-runs/" + url.PathEscape(runID)
}

func hubqRunTitle(r store.HubRun) string {
	return r.Pipeline + " #" + strconv.Itoa(r.Number)
}

// hubqPipelineItems lists one row per unfinished job, or one per run that has no job yet.
func hubqPipelineItems(runs []store.HubRun, jobs []store.HubJob) []hubqItem {
	byRun := map[string][]store.HubJob{}
	for _, j := range jobs {
		byRun[j.RunID] = append(byRun[j.RunID], j)
	}
	var out []hubqItem
	for _, r := range runs {
		base := pipelineRunPath(r.AppName, r.ID)
		runRow := hubqItem{ID: r.ID, Kind: hubqKindPipelineRun, State: hubqStateWaiting, App: r.AppName, RunID: r.ID,
			Title: hubqRunTitle(r), Since: r.CreatedAt, CancelPath: base + "/cancel"}
		own := byRun[r.ID]
		switch {
		case r.HoldState == store.HoldPending:
			runRow.Blocker = &hubqBlocker{Code: hubqBlockApproval}
		case len(own) > 0:
			for _, j := range own {
				out = append(out, hubqJobItem(r, j, base))
			}
			continue
		case r.Status == store.PipelineStatusWaitingApproval:
			runRow.Blocker = &hubqBlocker{Code: hubqBlockApproval}
		case r.Status == store.PipelineStatusRunning:
			runRow.State = hubqStateRunning
		case strings.HasPrefix(r.Reason, hubqQueuedBehind), strings.HasPrefix(r.Reason, hubqCancelWait):
			runRow.Blocker = &hubqBlocker{Code: hubqBlockConcurrency}
		default:
			runRow.Blocker = &hubqBlocker{Code: hubqBlockStarting}
		}
		out = append(out, runRow)
	}
	return out
}

func hubqJobItem(r store.HubRun, j store.HubJob, base string) hubqItem {
	it := hubqItem{ID: r.ID + "/" + j.Key, Kind: hubqKindPipelineJob, State: hubqStateWaiting, App: r.AppName, RunID: r.ID, JobKey: j.Key,
		Title: hubqRunTitle(r) + " " + j.Key, Since: r.CreatedAt, RunnerID: j.NodeID, CancelPath: base + "/jobs/" + url.PathEscape(j.Key) + "/cancel"}
	if j.StartedAt != nil {
		it.Since = *j.StartedAt
	}
	switch {
	case j.Status == store.PipelineStatusRunning:
		it.State = hubqStateRunning
	case j.Status == store.PipelineStatusWaitingApproval:
		it.Blocker = &hubqBlocker{Code: hubqBlockApproval}
	case strings.HasPrefix(j.Reason, hubqNodeWaitPrefix):
		it.Blocker = &hubqBlocker{Code: hubqBlockRunner}
	default:
		it.Blocker = &hubqBlocker{Code: hubqBlockDependency}
	}
	return it
}
