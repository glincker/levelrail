package deploytrace

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// bkEvent mirrors what the BuildKit relay emits: no Stage, no cache verdict.
func bkEvent(step string, cached bool, log string) StageObs {
	return StageObs{Step: step, Cached: cached, Completed: log == "", Log: log}
}

func stageLines(views []StageView) string {
	var b strings.Builder
	for _, v := range views {
		fmt.Fprintf(&b, "%s v=%d c=%d cache=%q state=%q;", v.Stage, v.Vertices, v.CachedVertices, v.Cache, v.CacheState)
	}
	return b.String()
}

func TestStageTrackerBuildKitStreamStagesUnchanged(t *testing.T) {
	sink := &stageSink{}
	tracker := NewStageTracker(New(sink, "golden", nil), func() int { return 5 })
	ctx := context.Background()
	for _, o := range []StageObs{
		bkEvent("[internal] load build definition from Dockerfile", true, ""),
		bkEvent("[internal] load metadata for docker.io/library/node:20", false, ""),
		bkEvent("[2/5] WORKDIR /app", true, ""),
		bkEvent("[3/5] RUN npm ci", true, ""),
		bkEvent("[3/5] RUN npm ci", false, "added 10 packages\n"),
		bkEvent("[4/5] RUN npm run build", false, ""),
		bkEvent("[4/5] RUN npm run build", false, "built\n"),
		bkEvent("exporting to image", false, ""),
		bkEvent("pushing layers", false, ""),
	} {
		tracker.Observe(ctx, o)
	}
	tracker.Finish(ctx)
	want := `source v=2 c=1 cache="partial" state="partial";install v=1 c=1 cache="hit" state="hit";build v=2 c=1 cache="partial" state="partial";export v=1 c=0 cache="miss" state="miss";push v=1 c=0 cache="miss" state="miss";`
	if got := stageLines(StagesFromRows(sink.list())); got != want {
		t.Fatalf("stages changed:\n got %s\nwant %s", got, want)
	}
}

func TestStageTrackerPrefersExplicitStage(t *testing.T) {
	sink := &stageSink{}
	tracker := NewStageTracker(New(sink, "explicit", nil), nil)
	ctx := context.Background()
	if got := tracker.Observe(ctx, StageObs{Step: "npm ci", Stage: StageBuild, Completed: true}); got != StageBuild {
		t.Fatalf("explicit stage = %q, want build", got)
	}
	if got := tracker.Observe(ctx, StageObs{Step: "npm ci", Stage: "not-a-stage", Completed: true}); got != StageBuild && got != StageInstall {
		t.Fatalf("unknown stage id = %q, want classified fallback", got)
	}
}

func TestCacheStateOfTable(t *testing.T) {
	cases := []struct {
		vertices, cached int
		want             string
	}{
		{0, 0, CacheUnknown},
		{3, 3, CacheHit},
		{3, 1, CachePartial},
		{3, 0, CacheMiss},
	}
	for _, c := range cases {
		if got := CacheStateOf(c.vertices, c.cached); got != c.want {
			t.Errorf("CacheStateOf(%d,%d) = %q, want %q", c.vertices, c.cached, got, c.want)
		}
	}
}

func TestStageTrackerDriverWithoutStageEventsOneRowCacheUnknown(t *testing.T) {
	sink := &stageSink{}
	tracker := NewStageTracker(New(sink, "fake", nil), func() int { return 5 })
	ctx := context.Background()
	for _, line := range []string{"step one\n", "step two\n", "done\n"} {
		tracker.Observe(ctx, StageObs{Log: line})
	}
	tracker.Finish(ctx)
	views := StagesFromRows(sink.list())
	if len(views) != 1 || views[0].CacheState != CacheUnknown || views[0].Cache != "" {
		t.Fatalf("views = %+v, want one row with unknown cache", views)
	}
}

func TestStageTrackerUnknownCacheNeverBecomesMiss(t *testing.T) {
	sink := &stageSink{}
	tracker := NewStageTracker(New(sink, "unk", nil), nil)
	ctx := context.Background()
	tracker.Observe(ctx, StageObs{Stage: StageBuild, Completed: true, CacheUnknown: true})
	tracker.Observe(ctx, StageObs{Stage: StageBuild, Completed: true, CacheUnknown: true})
	tracker.Finish(ctx)
	views := StagesFromRows(sink.list())
	if len(views) != 1 || views[0].CacheState != CacheUnknown || views[0].Vertices != 2 || views[0].MissCause != "" {
		t.Fatalf("views = %+v, want unknown cache over 2 vertices and no miss cause", views)
	}
}
