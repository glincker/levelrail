package api

import (
	"context"
	"net/http"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// Kinds and edge added for scheduled tasks and app pipelines.
const (
	TopologyKindCron     = "cron"
	TopologyKindPipeline = "pipeline"

	TopologyEdgeRunsFor = "runs_for"
)

// defaultTopologyJobNodeMax caps cron plus pipeline nodes per request; the
// env var lets an operator widen it without a rebuild.
const defaultTopologyJobNodeMax = 200

func topologyJobNodeMax() int {
	// ref: b1874d0a338e
	if v, err := strconv.Atoi(os.Getenv("LEVELRAIL_TOPOLOGY_JOB_NODE_MAX")); err == nil && v > 0 {
		return v
	}
	return defaultTopologyJobNodeMax
}

func cronNodeID(service, taskID string) string { return "cron:" + service + "/" + taskID }
func pipelineNodeID(id string) string          { return "pipeline:" + id }

// taskLabel prefers the operator's job name and falls back to the schedule.
func taskLabel(t store.ScheduledTask) string {
	if t.Name != "" {
		return t.Name
	}
	return t.Schedule
}

// nextCronRun is the next fire time of an enabled task, nil when disabled
// or the expression does not parse.
func nextCronRun(t store.ScheduledTask, now time.Time) *time.Time {
	if !t.Enabled {
		return nil
	}
	sched, err := cronexpr.Parse(t.Schedule)
	if err != nil {
		return nil
	}
	loc := time.UTC
	if l, lerr := time.LoadLocation(t.Timezone); lerr == nil && t.Timezone != "" {
		loc = l
	}
	n := cronexpr.NextInLocation(sched, now, loc)
	if n.IsZero() {
		return nil
	}
	return &n
}

// topologyJobScope says which pipeline scopes a request may show. ProjectID
// is set on the project route; Global marks the whole-install route. Sees is
// the caller's owner check for project and instance pipelines (nil denies).
type topologyJobScope struct {
	ProjectID string
	Global    bool
	Sees      func(scope, projectID string) bool
}

// latestRunsFunc returns the newest run per pipeline ID from one batch read.
type latestRunsFunc func(ids []string) map[string]store.PipelineRun

// pipelineTargets are the visible apps a pipeline definition deploys or
// touches. A definition that does not parse contributes none.
func pipelineTargets(p store.Pipeline, visible map[string]bool) []string {
	def, err := pipeline.Parse([]byte(p.YAML))
	if err != nil {
		return nil
	}
	own := store.PipelineOwnerApp(p.AppName)
	var out []string
	for _, a := range pipeline.TargetApps(def, own) {
		if visible[a] {
			out = append(out, a)
		}
	}
	return out
}

// pipelineOwnerAllowed runs the cheap checks before any YAML is parsed. Project
// and instance pipelines need the caller's owner access first; the project
// route then limits to its own project.
func pipelineOwnerAllowed(p store.Pipeline, visible map[string]bool, sc topologyJobScope) bool {
	switch p.Scope {
	case store.PipelineScopeProject:
		if p.ProjectID == "" || sc.Sees == nil || !sc.Sees(p.Scope, p.ProjectID) {
			return false
		}
		return sc.Global || p.ProjectID == sc.ProjectID
	case store.PipelineScopeInstance:
		return sc.Sees != nil && sc.Sees(p.Scope, "")
	}
	return visible[p.AppName]
}

// addJobNodes adds a cron node per scheduled task and a pipeline node per
// app, project or instance pipeline, each with a runs_for edge to the apps it
// runs for. Only apps already in the graph are considered, so a hidden app
// contributes nothing. Nodes carry name and last run state only, never the
// definition. Last runs come from one batch read, bounded by the cap.
func addJobNodes(g *topologyGraph, tasks map[string][]store.ScheduledTask, pipelines []store.Pipeline, latest latestRunsFunc, sc topologyJobScope, now time.Time, limit int) {
	visible := make(map[string]bool)
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindApp {
			visible[n.Label] = true
		}
	}
	apps := make([]string, 0, len(tasks))
	for app := range tasks {
		apps = append(apps, app)
	}
	sort.Strings(apps)

	added := 0
	for _, app := range apps {
		if !visible[app] {
			continue
		}
		for _, t := range tasks[app] {
			if added >= limit {
				break
			}
			added++
			f := &topologyFacts{Schedule: t.Schedule, LastResult: t.LastRunStatus, NextRunAt: nextCronRun(t, now)}
			if t.LastRunAt != nil {
				at := *t.LastRunAt
				f.LastRunAt = &at
			}
			g.Nodes = append(g.Nodes, topologyNode{ID: cronNodeID(app, t.ID), Kind: TopologyKindCron, Label: taskLabel(t), Facts: f})
			g.Edges = append(g.Edges, topologyEdge{From: cronNodeID(app, t.ID), To: appNodeID(app), Kind: TopologyEdgeRunsFor})
		}
	}

	// ID order keeps the cap deterministic whatever order the store returns.
	sorted := append([]store.Pipeline(nil), pipelines...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	type chosen struct {
		p       store.Pipeline
		targets []string
	}
	var picked []chosen
	for _, p := range sorted {
		if added >= limit {
			break
		}
		if p.Scope == "" {
			p.Scope = store.PipelineScopeApp
		}
		if !pipelineOwnerAllowed(p, visible, sc) {
			continue
		}
		targets := pipelineTargets(p, visible)
		// An instance pipeline on a project route shows only where it reaches.
		if p.Scope == store.PipelineScopeInstance && !sc.Global && len(targets) == 0 {
			continue
		}
		added++
		picked = append(picked, chosen{p, targets})
	}
	ids := make([]string, len(picked))
	for i, c := range picked {
		ids[i] = c.p.ID
	}
	var runs map[string]store.PipelineRun
	if len(ids) > 0 && latest != nil {
		runs = latest(ids)
	}
	for _, c := range picked {
		f := &topologyFacts{}
		if run, ok := runs[c.p.ID]; ok {
			f.LastResult, f.Branch = run.Status, run.Ref
			if run.FinishedAt != nil {
				at := *run.FinishedAt
				f.LastRunAt = &at
			}
		}
		id := pipelineNodeID(c.p.ID)
		g.Nodes = append(g.Nodes, topologyNode{ID: id, Kind: TopologyKindPipeline, Label: c.p.Name, Facts: f})
		seen := map[string]bool{}
		dests := c.targets
		if c.p.Scope == store.PipelineScopeApp {
			dests = append([]string{c.p.AppName}, dests...)
		}
		for _, a := range dests {
			if seen[a] {
				continue
			}
			seen[a] = true
			g.Edges = append(g.Edges, topologyEdge{From: id, To: appNodeID(a), Kind: TopologyEdgeRunsFor})
		}
	}
	sortTopologyGraph(g)
}

// topologyJobSources loads scheduled tasks in one batch query, the pipeline
// list in one query and the last runs in one batch read; all stay empty when
// the store is absent.
func (rt *Router) topologyJobSources(r *http.Request, g topologyGraph) (map[string][]store.ScheduledTask, []store.Pipeline, latestRunsFunc) {
	var names []string
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindApp {
			names = append(names, n.Label)
		}
	}
	if len(names) == 0 {
		return nil, nil, nil
	}
	tasks, err := rt.tasksForServices(r.Context(), names)
	if err != nil {
		tasks = nil
	}
	if rt.pipelineStore == nil {
		return tasks, nil, nil
	}
	pipes, err := rt.pipelineStore.ListPipelines(r.Context(), "")
	if err != nil {
		return tasks, nil, nil
	}
	return tasks, pipes, func(ids []string) map[string]store.PipelineRun {
		if b, ok := rt.pipelineStore.(interface {
			LatestPipelineRuns(ctx context.Context, ids []string) (map[string]store.PipelineRun, error)
		}); ok {
			m, err := b.LatestPipelineRuns(r.Context(), ids)
			if err != nil {
				return nil
			}
			return m
		}
		return nil
	}
}
