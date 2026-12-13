package cleanup

import (
	"context"
	"testing"
	"time"
)

type fakeArtifacts struct {
	rows    []ArtifactRef
	limits  map[string]ArtifactLimit
	removed []string
}

func (f *fakeArtifacts) Artifacts(context.Context) ([]ArtifactRef, error) { return f.rows, nil }
func (f *fakeArtifacts) Limits(context.Context) (map[string]ArtifactLimit, error) {
	return f.limits, nil
}
func (f *fakeArtifacts) Remove(_ context.Context, a ArtifactRef) error {
	f.removed = append(f.removed, a.ID)
	return nil
}

type intSettings struct{ days int }

func (intSettings) String(context.Context, string) string          { return "" }
func (intSettings) Bool(context.Context, string) bool              { return false }
func (intSettings) Duration(context.Context, string) time.Duration { return 0 }
func (s intSettings) Int(context.Context, string) int              { return s.days }

var artNow = time.Unix(10_000_000, 0)

func art(id, run, project string, ageDays int) ArtifactRef {
	return ArtifactRef{ID: id, RunID: run, ProjectID: project, Size: 10, CreatedAt: artNow.Add(-time.Duration(ageDays) * 24 * time.Hour)}
}

func ids(a []ArtifactRef) []string {
	out := make([]string, 0, len(a))
	for _, x := range a {
		out = append(out, x.ID)
	}
	return out
}

func TestPlanArtifactPruneKeepsNewestRunsPerProject(t *testing.T) {
	rows := []ArtifactRef{art("a1", "r3", "p", 1), art("a2", "r3", "p", 1), art("b", "r2", "p", 2), art("c", "r1", "p", 3), art("o", "r9", "other", 9)}
	got := ids(PlanArtifactPrune(rows, nil, 2, 0, artNow))
	if len(got) != 1 || got[0] != "c" {
		t.Fatalf("drop = %v, want only the third run of p", got)
	}
}

func TestPlanArtifactPruneOffByDefaultAndOwnLimitWins(t *testing.T) {
	rows := []ArtifactRef{art("a", "r2", "p", 1), art("b", "r1", "p", 40)}
	if got := PlanArtifactPrune(rows, nil, 0, 0, artNow); len(got) != 0 {
		t.Fatalf("no limits must drop nothing, got %v", ids(got))
	}
	own := map[string]ArtifactLimit{"p": {KeepDays: 30}}
	if got := ids(PlanArtifactPrune(rows, own, 1, 0, artNow)); len(got) != 1 || got[0] != "b" {
		t.Fatalf("own limit (30 days) replaces the global runs limit, drop = %v", got)
	}
	free := map[string]ArtifactLimit{"p": {}}
	if got := PlanArtifactPrune(rows, free, 1, 7, artNow); len(got) != 0 {
		t.Fatalf("a project with its own zero limits keeps everything, got %v", ids(got))
	}
}

func TestPipelineArtifactTargetDryRunWritesNothing(t *testing.T) {
	f := &fakeArtifacts{rows: []ArtifactRef{art("a", "r2", "p", 1), art("b", "r1", "p", 2)}}
	tg := PipelineArtifactTarget(f, intSettings{})
	tg.(*pipelineArtifactTarget).now = func() time.Time { return artNow }
	if imp, err := tg.Preview(context.Background(), 1); err != nil || imp.Rows != 1 || imp.Bytes != 10 {
		t.Fatalf("preview = %+v, %v", imp, err)
	}
	if res := tg.Run(context.Background(), 1, RunOptions{DryRun: true}); res.Rows != 1 || len(f.removed) != 0 {
		t.Fatalf("dry run = %+v, removed %v", res, f.removed)
	}
	if res := tg.Run(context.Background(), 1, RunOptions{}); res.Rows != 1 || len(f.removed) != 1 || f.removed[0] != "b" {
		t.Fatalf("run = %+v, removed %v", res, f.removed)
	}
}
