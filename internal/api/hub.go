package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/runview"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// hubResponse is GET /api/v1/hub: deploys and pipeline runs in one shape plus build nodes.
type hubResponse struct {
	Runs       []runview.Run         `json:"runs"`
	Nodes      []buildRunnerResource `json:"nodes"`
	Limit      int                   `json:"limit"`
	NextCursor string                `json:"next_cursor,omitempty"`
}

const (
	hubKindDeploy   = runview.KindDeploy
	hubKindPipeline = runview.KindPipeline
)

// hubDeployStatus maps the shared status words onto deploy statuses.
var hubDeployStatus = map[string]string{
	"running": store.DeploymentBuilding, "succeeded": store.DeploymentReady, "cancelled": store.DeploymentCanceled,
}

type hubRow struct {
	at  time.Time
	id  string
	run runview.Run
}

func (rt *Router) hubLimit(ctx context.Context, raw string) (int, error) {
	rs := rt.changesSettings()
	def := rs.Limit(ctx, runtimesettings.KeyHubDefaultLimit)
	maxRows := rs.Limit(ctx, runtimesettings.KeyHubMaxLimit)
	if raw == "" {
		return min(def, maxRows), nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, errHubLimit
	}
	return min(n, maxRows), nil
}

type hubError string

func (e hubError) Error() string { return string(e) }

const errHubLimit = hubError("limit must be a positive integer")

// handleGetHub handles GET /api/v1/hub. Rows are filtered per app; node cards need the same read right as the runner list.
func (rt *Router) handleGetHub(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	limit, err := rt.hubLimit(ctx, q.Get("limit"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status, kind, app := q.Get("status"), q.Get("kind"), q.Get("app")
	if kind != "" && kind != hubKindDeploy && kind != hubKindPipeline {
		writeError(w, http.StatusBadRequest, "kind must be deploy or pipeline")
		return
	}
	deployStatus, pipelineStatus := hubDeployStatus[status], ""
	if status != "" {
		if deployStatus == "" && slices.Contains(deploymentStatusValues, status) {
			deployStatus = status
		}
		if overviewStatuses[status] {
			pipelineStatus = status
		}
		if deployStatus == "" && pipelineStatus == "" {
			writeError(w, http.StatusBadRequest, "unknown status filter")
			return
		}
	}
	var cursorAt time.Time
	var cursorID string
	if c := q.Get("cursor"); c != "" {
		if cursorAt, cursorID, err = decodeRunCursor(c); err != nil {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
	}
	access, err := rt.hubQueueAccess(r)
	if err != nil {
		rt.internalError(w, "api: resolve hub access failed", err)
		return
	}

	var rows []hubRow
	floor := time.Time{}
	if kind != hubKindPipeline && (status == "" || deployStatus != "") {
		visible, err := rt.hubVisibleDeployApps(r, access)
		if err != nil {
			rt.internalError(w, "api: hub visibility failed", err)
			return
		}
		got, err := rt.hubDeploys(ctx, store.DeploymentFilter{App: app, VisibleApps: visible, Limit: limit + 1}, deployStatus, cursorAt, cursorID)
		if err != nil {
			rt.internalError(w, "api: hub deploys failed", err)
			return
		}
		rows = append(rows, got...)
	}
	if kind != hubKindDeploy && (status == "" || pipelineStatus != "") {
		got, scanned, err := rt.hubPipelines(ctx, access.canSee, store.PipelineRunFilter{App: app, Status: pipelineStatus}, limit+1, cursorAt, cursorID)
		if err != nil {
			rt.internalError(w, "api: hub pipelines failed", err)
			return
		}
		rows = append(rows, got...)
		floor = scanned
	}

	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].at.Equal(rows[j].at) {
			return rows[i].at.After(rows[j].at)
		}
		return rows[i].id > rows[j].id
	})
	// A pipeline scan that gave up early only vouches for rows newer than where it stopped.
	more := false
	if !floor.IsZero() {
		kept := rows[:0]
		for _, row := range rows {
			if row.at.Before(floor) {
				more = true
				continue
			}
			kept = append(kept, row)
		}
		rows = kept
	}
	if len(rows) > limit {
		rows, more = rows[:limit], true
	}
	resp := hubResponse{Runs: make([]runview.Run, 0, len(rows)), Nodes: []buildRunnerResource{}, Limit: limit}
	for _, row := range rows {
		resp.Runs = append(resp.Runs, row.run)
	}
	if more && len(rows) > 0 {
		last := rows[len(rows)-1]
		resp.NextCursor = encodeRunCursor(last.at, last.id)
	}
	if resp.Nodes, err = rt.hubNodes(r, access); err != nil {
		rt.internalError(w, "api: hub nodes failed", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) hubDeploys(ctx context.Context, f store.DeploymentFilter, status string, at time.Time, id string) ([]hubRow, error) {
	ds, ok := rt.deployAttempts.(deploymentStore)
	if !ok {
		return nil, nil
	}
	if status != "" {
		f.Statuses = []string{status}
	}
	if !at.IsZero() {
		f.Cursor = store.EncodeDeploymentCursor(at, id)
	}
	list, _, err := rt.listDeploymentsOverlaid(ctx, ds, f)
	if err != nil {
		return nil, err
	}
	built := rt.hubBuildRuns(ctx)
	now := time.Now()
	out := make([]hubRow, 0, len(list))
	for _, d := range list {
		var nodeID, why string
		if b, ok := built[d.Attempt.ServiceName+"\x00"+d.Attempt.Image]; ok {
			nodeID, why = b.NodeID, secretmask.Mask(b.RunnerReason)
		}
		stages := deploytrace.StagesFromRows(rt.traceRows(ctx, d.Attempt.ID))
		view := runview.FromDeploy(d.Attempt, buildStageInputs(stages), nodeID, why, now)
		view.Status = d.Status
		view.Reason = secretmask.Mask(d.Attempt.Error)
		out = append(out, hubRow{at: d.Attempt.StartedAt, id: d.Attempt.ID, run: view})
	}
	return out, nil
}

// hubBuildRuns indexes recent build runs by app and image tag to name the node a deploy built on.
func (rt *Router) hubBuildRuns(ctx context.Context) map[string]store.BuildRun {
	out := map[string]store.BuildRun{}
	if rt.buildPerf == nil {
		return out
	}
	runs, err := rt.buildPerf.ListAllBuildRuns(ctx, buildCenterMaxLimit)
	if err != nil {
		return out
	}
	for _, b := range runs {
		key := b.App + "\x00" + b.Tag
		if _, seen := out[key]; !seen {
			out[key] = b
		}
	}
	return out
}

// hubPipelines returns up to want readable runs. scanned is the position a capped scan stopped at, zero when it drained.
func (rt *Router) hubPipelines(ctx context.Context, canSee func(string) bool, f store.PipelineRunFilter, want int, at time.Time, id string) ([]hubRow, time.Time, error) {
	if rt.pipelineStore == nil {
		return nil, time.Time{}, nil
	}
	ov, ok := rt.pipelineStore.(PipelineOverviewStore)
	if !ok {
		return nil, time.Time{}, nil
	}
	f.BeforeCreated, f.BeforeID = at, id
	f.Limit = want
	now := time.Now()
	var out []hubRow
	var scanned time.Time
	for batch := 0; batch < overviewMaxBatches && len(out) < want; batch++ {
		page, err := ov.ListPipelineRunRows(ctx, f)
		if err != nil {
			return nil, time.Time{}, err
		}
		visible := make([]store.PipelineRunRow, 0, len(page))
		for _, row := range page {
			f.BeforeCreated, f.BeforeID = row.CreatedAt, row.ID
			if canSee(row.AppName) {
				visible = append(visible, row)
			}
		}
		jobsByRun, err := rt.pipelineJobsForRows(ctx, visible)
		if err != nil {
			return nil, time.Time{}, err
		}
		for _, row := range visible {
			jobs := jobsByRun[row.ID]
			view := runview.FromPipeline(store.PipelineRun{ID: row.ID, AppName: row.AppName, Status: row.Status, Reason: row.Reason,
				StartedAt: row.StartedAt, FinishedAt: row.FinishedAt}, jobs, now)
			view.Name = row.PipelineName
			out = append(out, hubRow{at: row.CreatedAt, id: row.ID, run: view})
		}
		if len(page) < want {
			return out, time.Time{}, nil
		}
		scanned = f.BeforeCreated
	}
	if len(out) >= want {
		return out, time.Time{}, nil
	}
	return out, scanned, nil
}

// hubVisibleDeployApps is visibleAppNames minus what an agent without production reach may not see.
func (rt *Router) hubVisibleDeployApps(r *http.Request, access hubqAccess) ([]string, error) {
	names, err := rt.visibleAppNames(r)
	if err != nil {
		return nil, err
	}
	if _, limited := rt.restrictedAgent(r); !limited {
		return names, nil
	}
	if names == nil {
		svcs, err := rt.apps.ListDesiredServices(r.Context())
		if err != nil {
			return nil, fmt.Errorf("api: hub list apps: %w", err)
		}
		for _, s := range svcs {
			names = append(names, s.Name)
		}
		names = append(names, visibleStackNames(svcs, access.canSee)...)
	}
	// Non nil even when empty: nil would lift the store filter.
	return slices.DeleteFunc(append([]string{}, names...), func(n string) bool { return !access.canSee(n) }), nil
}

// hubNodes lists build nodes only for callers who can read the runner list; last build apps are cut to visible ones.
func (rt *Router) hubNodes(r *http.Request, visible hubqAccess) ([]buildRunnerResource, error) {
	_, _, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return nil, fmt.Errorf("api: hub nodes caller: %w", err)
	}
	if !hasAbility(abilities, AbilityRead) {
		return []buildRunnerResource{}, nil
	}
	nodes := rt.buildRunnersView(r.Context()).Runners
	hideUnseenLastBuilds(nodes, visible.canSee)
	return nodes, nil
}

// pipelineJobBatcher loads the jobs of many runs in one call.
type pipelineJobBatcher interface {
	ListPipelineJobsForRuns(ctx context.Context, runIDs []string) (map[string][]store.PipelineJob, error)
}

// pipelineJobsForRows loads jobs for a page of runs with one batched call, falling back per run.
func (rt *Router) pipelineJobsForRows(ctx context.Context, rows []store.PipelineRunRow) (map[string][]store.PipelineJob, error) {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	if b, ok := rt.pipelineStore.(pipelineJobBatcher); ok {
		return b.ListPipelineJobsForRuns(ctx, ids)
	}
	out := make(map[string][]store.PipelineJob, len(ids))
	for _, id := range ids {
		jobs, err := rt.pipelineStore.ListPipelineJobs(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = jobs
	}
	return out, nil
}
