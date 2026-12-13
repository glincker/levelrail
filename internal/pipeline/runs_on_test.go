package pipeline

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const runsOnYAML = "version: 1\njobs:\n  a:\n    image: x\n    runs_on: [gpu, arch=arm64]\n    steps:\n      - run: echo a\n"

func TestRunsOnValidation(t *testing.T) {
	t.Parallel()
	def, issues := Validate([]byte(runsOnYAML))
	if len(issues) != 0 || len(def.Jobs["a"].RunsOn) != 2 {
		t.Fatalf("issues = %v", issues)
	}
	for _, bad := range []string{"[\"Bad Key\"]", "[\"a=b c\"]", "[gpu, gpu=x]", "[\"a=\"]"} {
		if _, issues := Validate([]byte(strings.Replace(runsOnYAML, "[gpu, arch=arm64]", bad, 1))); len(issues) == 0 {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestRunsOnReachesPlacerAndNeverFallsBack(t *testing.T) {
	t.Parallel()
	h := placementHarness(t, func(_ context.Context, r PlacementRequest) (Placement, error) {
		if r.RunsOn["arch"] != "arm64" || r.Isolated {
			return Placement{}, errors.New("bad request")
		}
		return Placement{}, errors.New("no build node carries label(s) gpu")
	})
	run := h.start(h.save(runsOnYAML), StartOptions{})
	if got := h.done(run.ID); got.Status != store.PipelineStatusFailed {
		t.Fatalf("run = %s", got.Status)
	}
	if r := h.jobs(run.ID)["a"].Reason; !strings.Contains(r, "label(s) gpu") {
		t.Errorf("reason = %q", r)
	}

	none := newHarness(t, okHandler)
	run = none.start(none.save(runsOnYAML), StartOptions{})
	if got := none.done(run.ID); got.Status != store.PipelineStatusFailed {
		t.Fatalf("without a placer runs_on must fail, got %s", got.Status)
	}
}

func TestPlacementWaitKeepsJobQueued(t *testing.T) {
	t.Parallel()
	var ready atomic.Bool
	h := placementHarness(t, func(context.Context, PlacementRequest) (Placement, error) {
		if !ready.Load() {
			return Placement{}, &WaitError{Reason: "builder is offline"}
		}
		return Placement{NodeID: "n1", Reason: "ok"}, nil
	})
	run := h.start(h.save(runsOnYAML), StartOptions{})
	for range 5 {
		if err := h.e.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	j := h.jobs(run.ID)["a"]
	if j.Status != store.PipelineStatusPending || !strings.Contains(j.Reason, "builder is offline") || !strings.Contains(j.Reason, "queue position 1") {
		t.Fatalf("job = %s %q", j.Status, j.Reason)
	}
	ready.Store(true)
	if got := h.done(run.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
}

func TestNamedNodeStillObeysPool(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	h.e.cfg.NodePool = func(_ context.Context, nodeID string, isolated bool) error {
		if nodeID == "u1" && !isolated {
			return errors.New("node u1 is in the untrusted pool")
		}
		return nil
	}
	y := strings.Replace(runsOnYAML, "runs_on: [gpu, arch=arm64]", "node: u1", 1)
	run := h.start(h.save(y), StartOptions{})
	if got := h.done(run.ID); got.Status != store.PipelineStatusFailed || !strings.Contains(h.dump(run.ID), "untrusted pool") {
		t.Fatalf("run = %s\n%s", got.Status, h.dump(run.ID))
	}
}

func TestQueueOrderSetsPositions(t *testing.T) {
	t.Parallel()
	h := placementHarness(t, func(context.Context, PlacementRequest) (Placement, error) {
		return Placement{}, &WaitError{Reason: "all nodes are busy"}
	})
	h.e.cfg.QueueOrder = func(_ context.Context, runs []store.PipelineRun) []store.PipelineRun {
		out := append([]store.PipelineRun(nil), runs...)
		slices.Reverse(out)
		return out
	}
	id := h.save(runsOnYAML)
	first := h.start(id, StartOptions{})
	second := h.start(id, StartOptions{})
	for range 3 {
		if err := h.e.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if r := h.jobs(second.ID)["a"].Reason; !strings.Contains(r, "queue position 1") {
		t.Errorf("newer run goes first under the custom order, reason = %q", r)
	}
	if r := h.jobs(first.ID)["a"].Reason; !strings.Contains(r, "queue position 2") {
		t.Errorf("older run reason = %q", r)
	}
}
