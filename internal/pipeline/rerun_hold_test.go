package pipeline

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRerunOfHeldOrRejectedRunStaysHeld(t *testing.T) {
	t.Parallel()
	h := newHarness(t, okHandler)
	p := h.save(retryYAML)
	run := h.start(p, StartOptions{Hold: "fork", Isolation: store.PipelineIsolationFork})
	again := func(label string) {
		t.Helper()
		next, err := h.e.Rerun(context.Background(), run.ID, "me", p)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if next.HoldState != store.HoldPending || next.HoldReason != "fork" || next.Isolation != store.PipelineIsolationFork {
			t.Fatalf("%s: rerun = hold %q %q isolation %q, want a held fork run", label, next.HoldState, next.HoldReason, next.Isolation)
		}
	}
	again("pending")
	if _, err := h.db.DecidePipelineRunHold(context.Background(), run.ID, false, "me", h.e.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	again("rejected")
}
