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
		fmt.Fprintf(&b, "%s v=%d c=%d cache=%q;", v.Stage, v.Vertices, v.CachedVertices, v.Cache)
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
	want := `source v=2 c=1 cache="partial";install v=1 c=1 cache="hit";build v=2 c=1 cache="partial";export v=1 c=0 cache="miss";push v=1 c=0 cache="miss";`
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
