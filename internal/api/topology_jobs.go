package api

import (
	"net/http"
	"os"
	"sort"
	"strconv"
	"time"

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

// addJobNodes adds a cron node per scheduled task and a pipeline node per
// app pipeline, each with a runs_for edge to its app. Only apps already in
// the graph are considered, so a hidden app contributes nothing. Pipeline
// last-run reads stay within limit, so work is bounded by the cap.
func addJobNodes(g *topologyGraph, tasks map[string][]store.ScheduledTask, pipelines []store.Pipeline, lastRun func(app, pipelineID string) (store.PipelineRun, bool), now time.Time, limit int) {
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
	for _, p := range pipelines {
		if added >= limit {
			break
		}
		if p.Scope != "" && p.Scope != store.PipelineScopeApp {
			continue
		}
		if !visible[p.AppName] {
			continue
		}
		added++
		f := &topologyFacts{}
		if run, ok := lastRun(p.AppName, p.ID); ok {
			f.LastResult, f.Branch = run.Status, run.Ref
			if run.FinishedAt != nil {
				at := *run.FinishedAt
				f.LastRunAt = &at
			}
		}
		g.Nodes = append(g.Nodes, topologyNode{ID: pipelineNodeID(p.ID), Kind: TopologyKindPipeline, Label: p.Name, Facts: f})
		g.Edges = append(g.Edges, topologyEdge{From: pipelineNodeID(p.ID), To: appNodeID(p.AppName), Kind: TopologyEdgeRunsFor})
	}
	sortTopologyGraph(g)
}

// topologyJobSources loads scheduled tasks in one batch query and the
// pipeline list in one query; both stay empty when the store is absent.
func (rt *Router) topologyJobSources(r *http.Request, g topologyGraph) (map[string][]store.ScheduledTask, []store.Pipeline, func(app, pipelineID string) (store.PipelineRun, bool)) {
	var names []string
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindApp {
			names = append(names, n.Label)
		}
	}
	none := func(string, string) (store.PipelineRun, bool) { return store.PipelineRun{}, false }
	if len(names) == 0 {
		return nil, nil, none
	}
	tasks, err := rt.tasksForServices(r.Context(), names)
	if err != nil {
		tasks = nil
	}
	if rt.pipelineStore == nil {
		return tasks, nil, none
	}
	pipes, err := rt.pipelineStore.ListPipelines(r.Context(), "")
	if err != nil {
		return tasks, nil, none
	}
	return tasks, pipes, func(app, pipelineID string) (store.PipelineRun, bool) {
		runs, err := rt.pipelineStore.ListPipelineRuns(r.Context(), app, pipelineID, 1)
		if err != nil || len(runs) == 0 {
			return store.PipelineRun{}, false
		}
		return runs[0], true
	}
}
