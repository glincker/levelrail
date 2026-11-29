package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func placementHarness(t *testing.T, placer Placer) *harness {
	t.Helper()
	h := newHarness(t, okHandler)
	h.e.cfg.Placer = placer
	return h
}

const placementYAML = "version: 1\non:\n  pull_request: {}\njobs:\n  a:\n    image: x\n    steps:\n      - run: echo a\n  b:\n    image: x\n    node: pinned1\n    steps:\n      - run: echo b\n"

func TestPipelinePlacementOnlyForJobsWithoutNode(t *testing.T) {
	t.Parallel()
	var asked []PlacementRequest
	h := placementHarness(t, func(_ context.Context, r PlacementRequest) (Placement, error) {
		asked = append(asked, r)
		return Placement{NodeID: "n7", Reason: "build placement: place 1 in the build order, n7"}, nil
	})
	run := h.start(h.save(placementYAML), StartOptions{Trigger: TriggerPullRequest})
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s (%s)\n%s", got.Status, got.Reason, h.dump(run.ID))
	}
	if len(asked) != 1 || asked[0].JobKey != "a" || !asked[0].Untrusted {
		t.Fatalf("placer asked = %+v, want only job a, untrusted", asked)
	}
	jobs := h.jobs(run.ID)
	if jobs["a"].NodeID != "n7" || jobs["b"].NodeID != "pinned1" {
		t.Errorf("nodes a=%q b=%q", jobs["a"].NodeID, jobs["b"].NodeID)
	}
	if !strings.Contains(h.logs(run.ID), "node placement: build placement: place 1") {
		t.Error("placement reason not logged")
	}
}

func TestPipelinePlacementRefusalFailsJobClearly(t *testing.T) {
	t.Parallel()
	h := placementHarness(t, func(context.Context, PlacementRequest) (Placement, error) {
		return Placement{}, errors.New("the control plane is set to never build")
	})
	run := h.start(h.save("version: 1\njobs:\n  a:\n    image: x\n    steps:\n      - run: echo a\n"), StartOptions{})
	got := h.done(run.ID)
	if got.Status != store.PipelineStatusFailed {
		t.Fatalf("run = %s, want failed", got.Status)
	}
	if r := h.jobs(run.ID)["a"].Reason; !strings.Contains(r, "never build") {
		t.Errorf("job reason = %q", r)
	}
}
