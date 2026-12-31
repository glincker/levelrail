package application

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const hungWait = 50 * time.Millisecond

// hungSub is a node whose agent calls never answer until release is closed.
type hungSub struct {
	release chan struct{}
	calls   *atomic.Int32
	deaf    bool // the agent call does not return on cancel, only on release
	inner   SpreadSub
}

func (h hungSub) block(ctx context.Context) error {
	h.calls.Add(1)
	if h.deaf {
		<-h.release
		return ctx.Err()
	}
	select {
	case <-h.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h hungSub) Reconcile(ctx context.Context) (reconcile.Result, error) {
	if err := h.block(ctx); err != nil {
		return notReady("InspectFailed", err), err
	}
	return h.inner.Reconcile(ctx)
}

func (h hungSub) Teardown(ctx context.Context) error {
	if err := h.block(ctx); err != nil {
		return err
	}
	return h.inner.Teardown(ctx)
}

type hungNode struct {
	release chan struct{}
	calls   atomic.Int32
	deaf    bool
	state   *SpreadNodeState
}

// hungController builds a fresh wrapper per call, like a pass does, with node "n1" hung.
func hungController(t *testing.T, h *spreadHarness, n *hungNode, edit func(*SpreadDeps)) *SpreadController {
	t.Helper()
	return h.controllerWith(func(d *SpreadDeps) {
		build := d.Build
		d.Build = func(node string, indexes []int, rec DeployRecorder) SpreadSub {
			sub := build(node, indexes, rec)
			if node == "n1" {
				return hungSub{release: n.release, calls: &n.calls, deaf: n.deaf, inner: sub}
			}
			return sub
		}
		d.Nodes = n.state
		d.NodeWait = func(context.Context) time.Duration { return hungWait }
		if edit != nil {
			edit(d)
		}
	})
}

func newHungNode(t *testing.T) *hungNode {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	n := &hungNode{release: make(chan struct{}), state: NewSpreadNodeState(ctx)}
	t.Cleanup(func() {
		defer cancel()
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if !n.state.Close(ctx) {
			t.Error("node calls still running, goroutine leak")
		}
	})
	return n
}

func reconcileInTime(t *testing.T, c *SpreadController) (reconcile.Result, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	res, err := c.Reconcile(ctx)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("Reconcile() took %s, a hung node stalled the pass", took)
	}
	return res, err
}

func TestSpreadHungNodeDoesNotStallOthers(t *testing.T) {
	h := newSpreadHarness(spreadSvc(3), []string{"", "n1", "n2"})
	n := newHungNode(t)

	res, err := reconcileInTime(t, hungController(t, h, n, nil))
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := h.rts["n2"].count(); got != 1 {
		t.Fatalf("n2 containers = %d, want 1 although n1 hangs", got)
	}
	cond := conditionOf(t, res)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != reasonNodeStuck || !strings.HasPrefix(cond.Message, "n1:") {
		t.Fatalf("condition = %+v, want False NodeStuck naming n1", cond)
	}
	if res.RequeueAfter == 0 || len(h.commits) != 0 || h.deploys != 0 {
		t.Errorf("requeue=%s commits=%v deploys=%d, want a requeue and no commit", res.RequeueAfter, h.commits, h.deploys)
	}

	// A second pass keeps healthy nodes converging and never calls the busy node again.
	h.svc.Image = "img:v2"
	if _, err := reconcileInTime(t, hungController(t, h, n, nil)); err != nil {
		t.Fatalf("second Reconcile() error = %v", err)
	}
	if n.calls.Load() != 1 {
		t.Fatalf("n1 calls = %d, want 1 while the first is still running", n.calls.Load())
	}
	for _, node := range []string{"", "n2"} {
		got := h.rts[node].names()
		if !slices.ContainsFunc(got, func(c string) bool {
			return strings.HasPrefix(c, releaseOf(replicaContainerName("web", "img:v2", "", 0)))
		}) || len(got) != 2 {
			t.Errorf("node %q containers = %v, want the new release next to the old one", node, got)
		}
	}

	close(n.release)
	waitIdle(t, n.state)
	res, err = reconcileInTime(t, hungController(t, h, n, nil))
	if err != nil {
		t.Fatalf("Reconcile() after release error = %v", err)
	}
	if cond := conditionOf(t, res); cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want ready once n1 answers", cond)
	}
	if len(h.commits) != 1 || h.deploys != 1 {
		t.Errorf("commits=%v deploys=%d, want one of each", h.commits, h.deploys)
	}
}

func TestSpreadHungNodeHoldsLaterNodesWhenOrderMatters(t *testing.T) {
	cases := map[string]func(*store.DesiredService){
		"recreate":        func(s *store.DesiredService) { s.Strategy = strategyRecreate },
		"pre-deploy hook": func(s *store.DesiredService) { s.Hooks = &store.ServiceHooks{PreDeploy: "migrate"} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			plan := []string{"", "n1", "n2"}
			if name == "pre-deploy hook" {
				plan = []string{"n1", "", "n2"}
			}
			svc := spreadSvc(3)
			mutate(svc)
			h := newSpreadHarness(svc, plan)
			n := newHungNode(t)
			for range 2 {
				if _, err := reconcileInTime(t, hungController(t, h, n, nil)); err != nil {
					t.Fatalf("Reconcile() error = %v", err)
				}
			}
			if rt := h.rts["n2"]; rt != nil && rt.count() != 0 {
				t.Errorf("n2 containers = %v, want none while n1 holds the order", rt.names())
			}
		})
	}
}

func TestSpreadHungStaleCleanupIsNotDone(t *testing.T) {
	svc := spreadSvc(2)
	svc.ReplicaNodes = []string{"", "n1"}
	h := newSpreadHarness(svc, []string{"", "n2"})
	n := newHungNode(t)
	cleaned := &atomic.Int32{}
	edit := func(d *SpreadDeps) {
		build := d.Build
		d.Build = func(node string, indexes []int, rec DeployRecorder) SpreadSub {
			sub := build(node, indexes, rec)
			if h, ok := sub.(hungSub); ok {
				return countingSub{SpreadSub: h, done: cleaned}
			}
			return sub
		}
	}

	c := hungController(t, h, n, edit)
	res, err := reconcileInTime(t, c)
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cond := conditionOf(t, res)
	if cond.Status != reconcile.ConditionTrue || cond.Reason != reasonNodeCleanupStuck || !strings.HasPrefix(cond.Message, "n1:") {
		t.Fatalf("condition = %+v, want True NodeCleanupStuck naming n1", cond)
	}
	if cleaned.Load() != 0 || n.calls.Load() != 1 {
		t.Errorf("cleaned=%d calls=%d, want nothing done and one call", cleaned.Load(), n.calls.Load())
	}
}

type countingSub struct {
	SpreadSub
	done *atomic.Int32
}

func (c countingSub) Reconcile(ctx context.Context) (reconcile.Result, error) {
	res, err := c.SpreadSub.Reconcile(ctx)
	if err == nil {
		c.done.Add(1)
	}
	return res, err
}

func waitIdle(t *testing.T, state *SpreadNodeState) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(state.busy("web")) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("node call never returned")
		}
		time.Sleep(time.Millisecond)
	}
}

// startHung leaves one detached call to n1 behind, as a pass over a hung node does.
func startHung(t *testing.T, deaf bool) (*spreadHarness, *hungNode) {
	t.Helper()
	h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
	n := newHungNode(t)
	n.deaf = deaf
	n.state.Observe([]store.DesiredService{*h.svc})
	c := hungController(t, h, n, nil)
	if _, err := reconcileInTime(t, c); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	return h, n
}

func assertNoContainer(t *testing.T, h *spreadHarness) {
	t.Helper()
	if rt := h.rts["n1"]; rt != nil && rt.count() != 0 {
		t.Fatalf("n1 containers = %v, a late call started the app", rt.names())
	}
}

func TestSpreadDeleteDuringHangIsNotDoneEarly(t *testing.T) {
	h, n := startHung(t, true)
	teardown := New("web", &fakeStore{svc: h.svc}, newFakeRuntime(0), WithSpreadNodes(n.state))
	short, cancel := context.WithTimeout(context.Background(), hungWait)
	defer cancel()
	if err := teardown.Teardown(short); err == nil {
		t.Fatal("Teardown() = nil while a node call is still running")
	}
	n.state.Observe(nil)
	close(n.release)
	waitIdle(t, n.state)
	assertNoContainer(t, h)
	if err := teardown.Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() after release error = %v", err)
	}
}

func TestSpreadTeardownCancelsAHungCall(t *testing.T) {
	h, n := startHung(t, false)
	if err := New("web", &fakeStore{svc: h.svc}, newFakeRuntime(0), WithSpreadNodes(n.state)).Teardown(context.Background()); err != nil {
		t.Fatalf("Teardown() error = %v", err)
	}
	close(n.release)
	assertNoContainer(t, h)
}

func TestSpreadStaleCallIsCancelled(t *testing.T) {
	cases := map[string]func(*store.DesiredService) []store.DesiredService{
		"deleted": func(*store.DesiredService) []store.DesiredService { return nil },
		"stopped": func(s *store.DesiredService) []store.DesiredService {
			s.Suspended = true
			return []store.DesiredService{*s}
		},
		"newer release": func(s *store.DesiredService) []store.DesiredService {
			s.Image = "img:v2"
			return []store.DesiredService{*s}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			h, n := startHung(t, false)
			next := *h.svc
			n.state.Observe(change(&next))
			waitIdle(t, n.state)
			close(n.release)
			assertNoContainer(t, h)
		})
	}
}

func TestSpreadZeroWaitKeepsTheBusyGuard(t *testing.T) {
	h, n := startHung(t, false)
	c := hungController(t, h, n, func(d *SpreadDeps) { d.NodeWait = nil })
	if _, err := reconcileInTime(t, c); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if n.calls.Load() != 1 {
		t.Errorf("n1 calls = %d, want no second call", n.calls.Load())
	}
}

func TestSpreadLateCreateFailureIsRecorded(t *testing.T) {
	cases := map[string]struct {
		newImage string
		want     int
	}{
		"same release":     {want: 1},
		"release moved on": {newImage: "img:v2", want: 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
			h.rts["n1"] = newFakeRuntime(0)
			h.rts["n1"].createErr = errBoom
			n := newHungNode(t)
			if _, err := reconcileInTime(t, hungController(t, h, n, nil)); err != nil {
				t.Fatalf("Reconcile() error = %v", err)
			}
			if len(h.rollouts.failed) != 0 {
				t.Fatalf("failed = %v before n1 answered", h.rollouts.failed)
			}
			if tc.newImage != "" {
				h.svc.Image = tc.newImage
			}
			close(n.release)
			waitIdle(t, n.state)
			got := h.rollouts.failed
			if len(got) != tc.want || (tc.want > 0 && !strings.HasPrefix(got[0], "img:v1|")) {
				t.Errorf("failed = %v, want %d for img:v1", got, tc.want)
			}
		})
	}
}
