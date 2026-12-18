package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func jobsFixture() (topologyGraph, map[string][]store.ScheduledTask, []store.Pipeline) {
	g := topologyGraph{Nodes: []topologyNode{{ID: "app:web", Kind: TopologyKindApp, Label: "web"}}}
	ran := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tasks := map[string][]store.ScheduledTask{
		"web":    {{ID: "t1", ServiceName: "web", Name: "nightly", Schedule: "0 3 * * *", Enabled: true, LastRunAt: &ran, LastRunStatus: "success"}},
		"hidden": {{ID: "t2", ServiceName: "hidden", Name: "secret-task", Schedule: "* * * * *", Enabled: true}},
	}
	pipes := []store.Pipeline{
		{ID: "p1", AppName: "web", Name: "build", Scope: store.PipelineScopeApp},
		{ID: "p2", AppName: "hidden", Name: "secret-pipeline", Scope: store.PipelineScopeApp},
	}
	return g, tasks, pipes
}

func lastRunStub(ids []string) map[string]store.PipelineRun {
	m := map[string]store.PipelineRun{}
	for _, id := range ids {
		m[id] = store.PipelineRun{Status: "failed", Ref: "main"}
	}
	return m
}

func seesAll(string, string) bool { return true }

var globalRoot = topologyJobScope{Global: true, Sees: seesAll}

const deployYAML = "version: 1\nname: x\njobs:\n  ship:\n    steps:\n      - uses: deploy\n        with:\n          service: api\n          token: hunter2\n"

func TestTopologyJobNodes(t *testing.T) {
	g, tasks, pipes := jobsFixture()
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	addJobNodes(&g, tasks, pipes, lastRunStub, globalRoot, now, 10)

	byID := map[string]topologyNode{}
	for _, n := range g.Nodes {
		byID[n.ID] = n
	}
	cron, ok := byID["cron:web/t1"]
	if !ok || cron.Kind != TopologyKindCron || cron.Facts.Schedule != "0 3 * * *" || cron.Facts.LastResult != "success" || cron.Facts.NextRunAt == nil {
		t.Fatalf("cron node = %+v", cron)
	}
	pipe, ok := byID["pipeline:p1"]
	if !ok || pipe.Facts.LastResult != "failed" || pipe.Facts.Branch != "main" {
		t.Fatalf("pipeline node = %+v", pipe)
	}
	// A hidden app never reached the graph, so its task and pipeline names must not appear.
	for id, n := range byID {
		if n.Label == "secret-task" || n.Label == "secret-pipeline" {
			t.Fatalf("hidden app leaked via %s", id)
		}
	}
	if len(g.Edges) != 2 {
		t.Fatalf("edges = %+v", g.Edges)
	}
}

func TestTopologyJobNodeCap(t *testing.T) {
	g, tasks, pipes := jobsFixture()
	addJobNodes(&g, tasks, pipes, lastRunStub, globalRoot, time.Now(), 1)
	if len(g.Nodes) != 2 {
		t.Fatalf("nodes = %d, want app plus one job", len(g.Nodes))
	}
	t.Setenv("LEVELRAIL_TOPOLOGY_JOB_NODE_MAX", "7")
	if topologyJobNodeMax() != 7 {
		t.Fatal("env cap ignored")
	}
}

func scopedFixture() (topologyGraph, []store.Pipeline) {
	g := topologyGraph{Nodes: []topologyNode{
		{ID: "app:web", Kind: TopologyKindApp, Label: "web"},
		{ID: "app:api", Kind: TopologyKindApp, Label: "api"},
	}}
	return g, []store.Pipeline{
		{ID: "pp", AppName: store.ProjectPipelineOwner("proj1"), Name: "proj-ship", Scope: store.PipelineScopeProject, ProjectID: "proj1", YAML: deployYAML},
		{ID: "po", AppName: store.ProjectPipelineOwner("other"), Name: "other-ship", Scope: store.PipelineScopeProject, ProjectID: "other", YAML: deployYAML},
		{ID: "pi", AppName: store.InstancePipelineOwner(), Name: "inst-ship", Scope: store.PipelineScopeInstance, YAML: deployYAML},
		{ID: "pn", AppName: store.InstancePipelineOwner(), Name: "inst-none", Scope: store.PipelineScopeInstance, YAML: "version: 1\nname: x\njobs:\n  a:\n    steps:\n      - run: echo\n"},
	}
}

func nodeLabels(g topologyGraph) map[string]bool {
	m := map[string]bool{}
	for _, n := range g.Nodes {
		m[n.Label] = true
	}
	return m
}

func TestTopologyScopedPipelinesProjectRoute(t *testing.T) {
	g, pipes := scopedFixture()
	addJobNodes(&g, nil, pipes, lastRunStub, topologyJobScope{ProjectID: "proj1", Sees: seesAll}, time.Now(), 10)
	got := nodeLabels(g)
	if !got["proj-ship"] || got["other-ship"] || !got["inst-ship"] || got["inst-none"] {
		t.Fatalf("nodes = %v", got)
	}
	var edge bool
	for _, e := range g.Edges {
		if e.From == "pipeline:pp" && e.To == "app:api" && e.Kind == TopologyEdgeRunsFor {
			edge = true
		}
	}
	if !edge {
		t.Fatalf("missing deploy edge: %+v", g.Edges)
	}
}

func TestTopologyScopedPipelinesNonRootAndGlobal(t *testing.T) {
	g, pipes := scopedFixture()
	addJobNodes(&g, nil, pipes, lastRunStub, topologyJobScope{ProjectID: "proj1", Sees: func(sc, _ string) bool { return sc == store.PipelineScopeProject }}, time.Now(), 10)
	if got := nodeLabels(g); got["inst-ship"] || got["inst-none"] || !got["proj-ship"] {
		t.Fatalf("non root nodes = %v", got)
	}
	g, pipes = scopedFixture()
	addJobNodes(&g, nil, pipes, lastRunStub, topologyJobScope{Global: true, Sees: func(sc, _ string) bool { return sc == store.PipelineScopeProject }}, time.Now(), 10)
	if got := nodeLabels(g); got["inst-ship"] || !got["proj-ship"] || !got["other-ship"] {
		t.Fatalf("global non root nodes = %v", got)
	}
	// A visible target app alone never opens a project pipeline, and a nil
	// check denies everything, as for a restricted agent.
	g, pipes = scopedFixture()
	addJobNodes(&g, nil, pipes, lastRunStub, topologyJobScope{Global: true}, time.Now(), 10)
	if len(g.Nodes) != 2 {
		t.Fatalf("pipeline leaked without owner access: %+v", g.Nodes)
	}
	// Access to proj1 only: the other project stays hidden on both routes.
	only1 := func(sc, id string) bool { return sc == store.PipelineScopeProject && id == "proj1" }
	g, pipes = scopedFixture()
	addJobNodes(&g, nil, pipes, lastRunStub, topologyJobScope{Global: true, Sees: only1}, time.Now(), 10)
	if got := nodeLabels(g); !got["proj-ship"] || got["other-ship"] {
		t.Fatalf("cross project nodes = %v", got)
	}
	g, pipes = scopedFixture()
	addJobNodes(&g, nil, pipes, lastRunStub, topologyJobScope{ProjectID: "other", Sees: only1}, time.Now(), 10)
	if got := nodeLabels(g); got["other-ship"] || got["proj-ship"] {
		t.Fatalf("project route without owner access = %v", got)
	}
}

func TestTopologyScopedPipelineCapAndRedaction(t *testing.T) {
	g, pipes := scopedFixture()
	addJobNodes(&g, nil, pipes, lastRunStub, globalRoot, time.Now(), 2)
	if len(g.Nodes) != 4 {
		t.Fatalf("nodes = %d, want 2 apps plus 2 pipelines", len(g.Nodes))
	}
	raw, _ := json.Marshal(g)
	for _, bad := range []string{"hunter2", "deploy", "token", "echo"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("graph exposes %q: %s", bad, raw)
		}
	}
}
