package api

import (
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

func lastRunStub(_, _ string) (store.PipelineRun, bool) {
	return store.PipelineRun{Status: "failed", Ref: "main"}, true
}

func TestTopologyJobNodes(t *testing.T) {
	g, tasks, pipes := jobsFixture()
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	addJobNodes(&g, tasks, pipes, lastRunStub, now, 10)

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
	addJobNodes(&g, tasks, pipes, lastRunStub, time.Now(), 1)
	if len(g.Nodes) != 2 {
		t.Fatalf("nodes = %d, want app plus one job", len(g.Nodes))
	}
	t.Setenv("LEVELRAIL_TOPOLOGY_JOB_NODE_MAX", "7")
	if topologyJobNodeMax() != 7 {
		t.Fatal("env cap ignored")
	}
}
