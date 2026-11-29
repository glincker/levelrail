package application

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// inspectRollouts enforces no store guard, so the controller's own guards are what the tests exercise.
type inspectRollouts struct {
	fakeRollouts
	records  int
	recovers []string
}

func (r *inspectRollouts) RecordInspectFailure(_ context.Context, _, _, _ string) (string, error) {
	r.records++
	return "att_1", nil
}

func (r *inspectRollouts) RecoverInspectFailure(_ context.Context, _, _, id, _ string) error {
	r.recovers = append(r.recovers, id)
	return nil
}

func inspectCtrl(rt *fakeRuntime, rec *inspectRollouts, n int) *Controller {
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	return New("web", &fakeStore{svc: desired}, rt, WithRolloutRecorder(rec),
		WithInspectFailThreshold(func(context.Context) int { return n }))
}

func pass(c *Controller, n int) {
	for range n {
		_, _ = c.Reconcile(context.Background())
	}
}

func TestInspectFail_FlipsAtThresholdAndRecoversWithTrackedID(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.inspectErr = errors.New("Cannot connect to the Docker daemon")
	rec := &inspectRollouts{}
	c := inspectCtrl(rt, rec, 3)
	pass(c, 2)
	if rec.records != 0 {
		t.Fatalf("recorded after 2 of 3 failures: %d", rec.records)
	}
	pass(c, 2)
	if rec.records != 1 {
		t.Fatalf("records = %d, want exactly 1 once the threshold is reached", rec.records)
	}
	rt.inspectErr = nil
	pass(c, 1)
	if len(rec.recovers) != 1 || rec.recovers[0] != "att_1" {
		t.Fatalf("recovers = %v, want the tracked attempt id once", rec.recovers)
	}
}

func TestInspectFail_ServedReleaseIsNeverRecorded(t *testing.T) {
	rt := newFakeRuntime(0)
	rec := &inspectRollouts{}
	c := inspectCtrl(rt, rec, 2)
	pass(c, 1)
	rt.inspectErr = errors.New("daemon down")
	pass(c, 6)
	if rec.records != 0 {
		t.Fatalf("records = %d, a release seen serving must not be failed by an outage", rec.records)
	}
}

func TestInspectFail_FirstReadyPassAfterRestartRecovers(t *testing.T) {
	rt := newFakeRuntime(0)
	rec := &inspectRollouts{}
	c := inspectCtrl(rt, rec, 2)
	pass(c, 3)
	if len(rec.recovers) != 1 || rec.recovers[0] != "" {
		t.Fatalf("recovers = %v, want one id-less lookup on the first ready pass", rec.recovers)
	}
	pass(c, 3)
	if len(rec.recovers) != 1 {
		t.Fatalf("recovers = %v, later ready passes must not write", rec.recovers)
	}
}
