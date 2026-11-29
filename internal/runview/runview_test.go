package runview

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRunViewFromPipeline(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	start := now.Add(-8 * time.Second)
	end := now.Add(-3 * time.Second)
	code := 1
	run := store.PipelineRun{ID: "r1", AppName: "web", Status: "failed", StartedAt: &start, FinishedAt: &end}
	jobs := []store.PipelineJob{
		{Key: "build", Status: "succeeded", NeedsJSON: "[]", MatrixJSON: "{}", StartedAt: &start, FinishedAt: &end,
			Steps: []store.PipelineStep{{Index: 0, Name: "go build", Status: "succeeded", StartedAt: &start, FinishedAt: &end}}},
		{Key: "test (go=1.22)", DisplayName: "test", Status: "failed", NeedsJSON: `["build"]`, MatrixJSON: `{"go":"1.22"}`, NodeID: "n1",
			Steps: []store.PipelineStep{{Index: 0, Name: "go test", Status: "failed", ExitCode: &code}}},
	}
	got := FromPipeline(run, jobs, now)
	if got.Kind != KindPipeline || got.DurationMS != 5000 || len(got.Stages) != 2 {
		t.Fatalf("run = %+v", got)
	}
	b, tst := got.Stages[0], got.Stages[1]
	if b.Name != "build" || b.Cache.State != CacheUnknown || b.DurationMS != 5000 || len(b.Steps) != 1 {
		t.Fatalf("build stage = %+v", b)
	}
	if tst.Needs[0] != "build" || tst.Matrix["go"] != "1.22" || tst.Node == nil || tst.Node.ID != "n1" || *tst.Steps[0].ExitCode != 1 {
		t.Fatalf("test stage = %+v", tst)
	}
	if tst.DurationMS != 0 {
		t.Fatalf("unstarted job duration = %d", tst.DurationMS)
	}
}

func TestRunViewFromDeploy(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	st := now.Add(-30 * time.Second)
	a := store.DeployAttempt{ID: "d1", ServiceName: "web", Status: "running", StartedAt: st}
	stages := []BuildStage{
		{Stage: "fetch", Status: "succeeded", StartedAt: st, DurationMS: 100, CacheState: "hit", Vertices: 2, CachedCount: 2},
		{Stage: "build", Status: "running", StartedAt: st, CacheState: "weird", MissCause: "base changed"},
	}
	got := FromDeploy(a, stages, "n2", "least loaded", now)
	if got.Kind != KindDeploy || got.DurationMS != 30000 || len(got.Stages) != 2 {
		t.Fatalf("run = %+v", got)
	}
	if got.Stages[0].Cache.State != CacheHit || got.Stages[0].Needs == nil || len(got.Stages[0].Needs) != 0 {
		t.Fatalf("stage0 = %+v", got.Stages[0])
	}
	s1 := got.Stages[1]
	if s1.Needs[0] != "fetch" || s1.Cache.State != CacheUnknown || s1.Cache.MissCause != "base changed" || s1.Node.Why != "least loaded" {
		t.Fatalf("stage1 = %+v", s1)
	}
}

func TestRunViewCarriesStageName(t *testing.T) {
	got := FromPipeline(store.PipelineRun{ID: "r"}, []store.PipelineJob{{Key: "unit", Stage: "test", NeedsJSON: "[]", MatrixJSON: "{}"}}, time.Now())
	if got.Stages[0].StageName != "test" {
		t.Fatalf("stage name = %q", got.Stages[0].StageName)
	}
}

func TestPipelinePlacementReasonShowsOnNode(t *testing.T) {
	t.Parallel()
	jobs := []store.PipelineJob{{Key: "a", Status: "running", NodeID: "n1", Reason: store.PipelinePlacedPrefix + "default build node n1"}}
	got := FromPipeline(store.PipelineRun{ID: "r"}, jobs, time.Now())
	if n := got.Stages[0].Node; n == nil || n.ID != "n1" || n.Why != "default build node n1" {
		t.Fatalf("node = %+v", n)
	}
}
