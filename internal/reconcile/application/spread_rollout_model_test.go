package application

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// modelRow mirrors a deploy_attempts row: failed is terminal and serving only lands on a succeeded row.
type modelRow struct{ image, status, state, err string }

type modelRollouts struct {
	mu       sync.Mutex
	rows     []*modelRow
	writes   int
	records  int
	recovers int
}

func (m *modelRollouts) newest(image string, ok func(*modelRow) bool) *modelRow {
	for i := len(m.rows) - 1; i >= 0; i-- {
		if m.rows[i].image == image && ok(m.rows[i]) {
			return m.rows[i]
		}
	}
	return nil
}

func (m *modelRollouts) row(image string) *modelRow {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.newest(image, func(*modelRow) bool { return true })
}

func (m *modelRollouts) RecordRollout(_ context.Context, _, image, state, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	r := m.newest(image, func(r *modelRow) bool { return r.status == store.DeployAttemptStatusSucceeded })
	if r == nil {
		return nil
	}
	r.state = state
	if state == store.RolloutStateServing {
		for _, o := range m.rows {
			if o != r && o.state == store.RolloutStateServing {
				o.state = store.RolloutStateSuperseded
			}
		}
	}
	return nil
}

func (m *modelRollouts) RecordRolloutFailure(_ context.Context, _, image, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	if r := m.newest(image, func(r *modelRow) bool { return r.status == store.DeployAttemptStatusSucceeded }); r != nil {
		r.status, r.state, r.err = store.DeployAttemptStatusFailed, store.RolloutStateFailed, reason
	}
	return nil
}

func (m *modelRollouts) RecordInspectFailure(_ context.Context, _, image, reason string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records++
	r := m.newest(image, func(r *modelRow) bool {
		return r.status == store.DeployAttemptStatusSucceeded && r.state != store.RolloutStateServing
	})
	if r == nil {
		return "", nil
	}
	r.status, r.state, r.err = store.DeployAttemptStatusFailed, store.RolloutStateFailed, reason
	return "att", nil
}

func (m *modelRollouts) RecoverInspectFailure(_ context.Context, _, image, _, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recovers++
	if r := m.newest(image, func(r *modelRow) bool {
		return r.status == store.DeployAttemptStatusFailed && strings.HasPrefix(r.err, store.InspectFailureReasonPrefix)
	}); r != nil {
		r.status, r.state, r.err = store.DeployAttemptStatusSucceeded, store.RolloutStateServing, ""
	}
	return nil
}

// seqStore returns desired states in order, repeating the last, so a pass can see the desired image change.
type seqStore struct {
	*fakeStore
	mu    sync.Mutex
	reads []*store.DesiredService
	n     int
}

func (s *seqStore) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := min(s.n, len(s.reads)-1)
	s.n++
	cp := *s.reads[i]
	return &cp, nil
}

type modelHarness struct {
	rts       map[string]*fakeRuntime
	model     *modelRollouts
	subSvc    *store.DesiredService
	wrapperIn []*store.DesiredService
	plan      []string
	threshold int
}

func newModelHarness(image string, plan []string) *modelHarness {
	svc := spreadSvc(len(plan))
	svc.Image = image
	return &modelHarness{rts: map[string]*fakeRuntime{}, model: &modelRollouts{}, subSvc: svc, wrapperIn: []*store.DesiredService{svc}, plan: plan}
}

func (h *modelHarness) controller() *SpreadController {
	return NewSpreadController("web", SpreadDeps{
		Store:                &seqStore{fakeStore: &fakeStore{svc: h.subSvc}, reads: h.wrapperIn},
		Plan:                 func(context.Context, *store.DesiredService) ([]string, string) { return h.plan, "" },
		Rollouts:             h.model,
		InspectFailThreshold: func(context.Context) int { return h.threshold },
		Build: func(node string, indexes []int, rec DeployRecorder) SpreadSub {
			rt, ok := h.rts[node]
			if !ok {
				rt = newFakeRuntime(0)
				h.rts[node] = rt
			}
			// The real recorder comes after the capture on purpose: the capture must still win.
			opts := []Option{WithSpreadCapture(rec), WithRolloutRecorder(h.model)}
			if indexes != nil {
				opts = append(opts, WithReplicaIndexes(indexes))
			}
			return New("web", &fakeStore{svc: h.subSvc}, rt, opts...)
		},
	})
}

func (h *modelHarness) pass(t *testing.T, c *SpreadController) {
	t.Helper()
	_, _ = c.Reconcile(context.Background())
}

func wantRow(t *testing.T, m *modelRollouts, image, status, state string) {
	t.Helper()
	r := m.row(image)
	if r == nil {
		t.Fatalf("no row for %s", image)
	}
	if r.status != status || r.state != state {
		t.Fatalf("%s row = status %q state %q, want %q %q", image, r.status, r.state, status, state)
	}
}

func TestSpreadWrapperIsTheOnlyRolloutWriter(t *testing.T) {
	h := newModelHarness("img:v1", []string{"", "n1", "n2"})
	h.model.rows = []*modelRow{{image: "img:v1", status: store.DeployAttemptStatusSucceeded}}
	h.pass(t, h.controller())
	if h.model.writes != 1 {
		t.Fatalf("rollout writes = %d, want one from the wrapper (a sub wrote around the capture)", h.model.writes)
	}
	wantRow(t, h.model, "img:v1", store.DeployAttemptStatusSucceeded, store.RolloutStateServing)
}

func TestSpreadRecoverableErrorNeverFailsServingRelease(t *testing.T) {
	h := newModelHarness("img:v1", []string{"", "n1", "n2"})
	h.model.rows = []*modelRow{{image: "img:v1", status: store.DeployAttemptStatusSucceeded}}
	c := h.controller()
	h.pass(t, c)
	h.rts["n1"].inspectErr = errBoom
	h.pass(t, c)
	wantRow(t, h.model, "img:v1", store.DeployAttemptStatusSucceeded, store.RolloutStateServing)
}

func TestSpreadMismatchOnNonPrimaryNodeIsMismatchNotFailed(t *testing.T) {
	const ref = "nginx:latest@sha256:new"
	h := newModelHarness(ref, []string{"", "n1"})
	h.model.rows = []*modelRow{{image: ref, status: store.DeployAttemptStatusSucceeded}}
	rt := newDigestRuntime(map[string]string{ref: "sha256:cfgnew"})
	rt.stuckID = "sha256:cfgold"
	rt.seedRunning(replicaContainerName("web", ref, "", 1), "sha256:cfgold", rt.now)
	h.rts["n1"] = rt.fakeRuntime
	c := NewSpreadController("web", SpreadDeps{
		Store:    &fakeStore{svc: h.subSvc},
		Plan:     func(context.Context, *store.DesiredService) ([]string, string) { return h.plan, "" },
		Rollouts: h.model,
		Build: func(node string, indexes []int, rec DeployRecorder) SpreadSub {
			var run docker.Runtime = newFakeRuntime(0)
			if node == "n1" {
				run = rt
			}
			return New("web", &fakeStore{svc: h.subSvc}, run, WithSpreadCapture(rec), WithRolloutRecorder(h.model), WithReplicaIndexes(indexes))
		},
	})
	h.pass(t, c)
	wantRow(t, h.model, ref, store.DeployAttemptStatusSucceeded, store.RolloutStateMismatch)
}

func TestSpreadNonPrimaryCreateFailureIsStillRecorded(t *testing.T) {
	h := newModelHarness("img:v1", []string{"", "n1"})
	h.model.rows = []*modelRow{{image: "img:v1", status: store.DeployAttemptStatusSucceeded}}
	h.rts["n1"] = newFakeRuntime(0)
	h.rts["n1"].createErr = errBoom
	h.pass(t, h.controller())
	wantRow(t, h.model, "img:v1", store.DeployAttemptStatusFailed, store.RolloutStateFailed)
}

func TestSpreadDesiredImageChangesMidPassKeepsServingRelease(t *testing.T) {
	h := newModelHarness("img:v1", []string{"", "n1"})
	v2 := *h.subSvc
	v2.Image = "img:v2"
	h.model.rows = []*modelRow{
		{image: "img:v1", status: store.DeployAttemptStatusSucceeded, state: store.RolloutStateServing},
		{image: "img:v2", status: store.DeployAttemptStatusSucceeded},
	}
	// The wrapper reads v1 first and v2 once the subs are done, while n1 is blocked on v1.
	h.wrapperIn = []*store.DesiredService{h.subSvc, &v2}
	h.rts["n1"] = newFakeRuntime(0)
	h.rts["n1"].createErr = errBoom
	h.pass(t, h.controller())
	wantRow(t, h.model, "img:v1", store.DeployAttemptStatusSucceeded, store.RolloutStateServing)
	wantRow(t, h.model, "img:v2", store.DeployAttemptStatusSucceeded, "")
}

func TestSpreadSubsOnOlderImageNeverStampNewerDesired(t *testing.T) {
	h := newModelHarness("img:v1", []string{"", "n1"})
	v2 := *h.subSvc
	v2.Image = "img:v2"
	h.model.rows = []*modelRow{
		{image: "img:v1", status: store.DeployAttemptStatusSucceeded, state: store.RolloutStateServing},
		{image: "img:v2", status: store.DeployAttemptStatusSucceeded},
	}
	// The wrapper starts on v2 while its subs still read v1 and n1 fails.
	h.wrapperIn = []*store.DesiredService{&v2}
	h.rts["n1"] = newFakeRuntime(0)
	h.rts["n1"].createErr = errBoom
	h.pass(t, h.controller())
	wantRow(t, h.model, "img:v2", store.DeployAttemptStatusSucceeded, "")
	wantRow(t, h.model, "img:v1", store.DeployAttemptStatusSucceeded, store.RolloutStateServing)
}

func TestSpreadInspectFailureIsThresholdedAndHealed(t *testing.T) {
	h := newModelHarness("img:v1", []string{"", "n1"})
	h.threshold = 2
	h.model.rows = []*modelRow{{image: "img:v1", status: store.DeployAttemptStatusSucceeded}}
	h.rts["n1"] = newFakeRuntime(0)
	h.rts["n1"].inspectErr = errBoom
	c := h.controller()
	h.pass(t, c)
	if h.model.records != 0 {
		t.Fatalf("inspect failure recorded after one pass: %d", h.model.records)
	}
	h.pass(t, c)
	wantRow(t, h.model, "img:v1", store.DeployAttemptStatusFailed, store.RolloutStateFailed)
	h.rts["n1"].inspectErr = nil
	h.pass(t, c)
	wantRow(t, h.model, "img:v1", store.DeployAttemptStatusSucceeded, store.RolloutStateServing)
}

func TestWithDeployRecorderLeavesRolloutsNil(t *testing.T) {
	c := New("web", &fakeStore{svc: spreadSvc(1)}, newFakeRuntime(0), WithDeployRecorder(&rolloutCapture{}))
	if c.rollouts != nil {
		t.Fatal("WithDeployRecorder installed a rollout recorder as a side effect")
	}
	_ = reconcile.Result{}
}
