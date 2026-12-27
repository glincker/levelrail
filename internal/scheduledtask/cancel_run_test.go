package scheduledtask

import (
	"context"
	"testing"
)

func TestRunner_CancelRun(t *testing.T) {
	r := &Runner{}
	ctx, untrack := r.trackStop(context.Background(), "jr_1")

	if r.CancelRun("jr_other") {
		t.Fatal("unknown run reported as cancelled")
	}
	if !r.CancelRun("jr_1") || !isCancelled(ctx) {
		t.Fatal("tracked run was not cancelled by the operator cause")
	}

	untrack()
	if r.CancelRun("jr_1") {
		t.Fatal("finished run still cancellable")
	}
}
