package application

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type spreadHarness struct {
	rts      map[string]*fakeRuntime
	builds   map[string][]int
	fenced   map[string]int
	commits  [][]string
	deploys  int
	mu       sync.Mutex
	svc      *store.DesiredService
	planNode []string
	rollouts *fakeRollouts
}

func newSpreadHarness(svc *store.DesiredService, plan []string) *spreadHarness {
	return &spreadHarness{rts: map[string]*fakeRuntime{}, builds: map[string][]int{}, fenced: map[string]int{}, svc: svc, planNode: plan, rollouts: &fakeRollouts{}}
}

func (h *spreadHarness) RecordDeploy(context.Context, string, time.Time) error {
	h.deploys++
	return nil
}

func (h *spreadHarness) controller() *SpreadController {
	return NewSpreadController(h.svc.Name, SpreadDeps{
		Store: &fakeStore{svc: h.svc},
		Plan:  func(context.Context, *store.DesiredService) ([]string, string) { return h.planNode, "" },
		Commit: func(_ context.Context, _ string, nodes []string) error {
			h.commits = append(h.commits, nodes)
			return nil
		},
		Recorder: h,
		Rollouts: h.rollouts,
		Build: func(node string, indexes []int, rec DeployRecorder) SpreadSub {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.builds[node] = indexes
			rt, ok := h.rts[node]
			if !ok {
				rt = newFakeRuntime(0)
				h.rts[node] = rt
			}
			opts := []Option{WithFence(func(ctx context.Context, _ string) context.Context {
				h.mu.Lock()
				h.fenced[node]++
				h.mu.Unlock()
				return ctx
			}), WithRolloutRecorder(h.rollouts), WithSpreadCapture(rec)}
			if indexes != nil {
				opts = append(opts, WithReplicaIndexes(indexes))
			}
			return New(h.svc.Name, &fakeStore{svc: h.svc}, rt, opts...)
		},
	})
}

var errBoom = errors.New("boom")

func spreadSvc(replicas int) *store.DesiredService {
	return &store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Strategy: store.DefaultDeployStrategy, Replicas: replicas, NodeID: ""}
}

func TestSpreadControllersSplitReplicasByNode(t *testing.T) {
	h := newSpreadHarness(spreadSvc(3), []string{"", "n1", ""})
	if _, err := h.controller().Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if !slices.Equal(h.builds[""], []int{0, 2}) || !slices.Equal(h.builds["n1"], []int{1}) {
		t.Fatalf("builds = %v, want control plane [0 2] and n1 [1]", h.builds)
	}
	if got := h.rts[""].names(); !slices.Contains(got, replicaContainerName("web", "img:v1", "", 2)) || len(got) != 2 {
		t.Errorf("control plane containers = %v, want replicas 0 and 2", got)
	}
	if got := h.rts["n1"].names(); !slices.Equal(got, []string{replicaContainerName("web", "img:v1", "", 1)}) {
		t.Errorf("n1 containers = %v, want replica 1 only", got)
	}
	if len(h.commits) != 1 || !slices.Equal(h.commits[0], []string{"", "n1", ""}) {
		t.Errorf("commits = %v, want one commit of the plan", h.commits)
	}
	if h.deploys != 1 {
		t.Errorf("deploy records = %d, want 1", h.deploys)
	}
}

func TestSpreadStatusAggregatesAcrossNodes(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
	c := h.controller()
	h.rts["n1"] = newFakeRuntime(0)
	h.rts["n1"].createErr = errBoom
	res, _ := c.Reconcile(context.Background())
	cond := conditionOf(t, res)
	if cond.Status != reconcile.ConditionFalse || cond.Reason != "CreateFailed" {
		t.Fatalf("condition = %+v, want False CreateFailed from n1", cond)
	}
	if len(h.commits) != 0 || h.deploys != 0 {
		t.Errorf("commits=%v deploys=%d, want none while a node is not ready", h.commits, h.deploys)
	}
	h.rts["n1"].createErr = nil
	res, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, res); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
		t.Errorf("condition = %+v, want True Deployed", cond)
	}
}

func TestSpreadEmptyReplicaNodesUnchanged(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), nil)
	if _, err := h.controller().Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	indexes, built := h.builds[""]
	if !built || indexes != nil || len(h.builds) != 1 {
		t.Fatalf("builds = %v, want one unfiltered controller on the home node", h.builds)
	}
	if len(h.commits) != 0 {
		t.Errorf("commits = %v, want none for an unspread service", h.commits)
	}
	if h.rts[""].count() != 2 {
		t.Errorf("containers = %d, want 2", h.rts[""].count())
	}
}

func TestSpreadFenceCarriedPerNode(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
	if _, err := h.controller().Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	for _, node := range []string{"", "n1"} {
		if h.fenced[node] == 0 {
			t.Errorf("node %q ran without the fence stamp, counts = %v", node, h.fenced)
		}
	}
}

func (h *spreadHarness) controllerWith(edit func(*SpreadDeps)) *SpreadController {
	c := h.controller()
	edit(&c.deps)
	return c
}

func seedReplicas(rt *fakeRuntime, n int) {
	for i := range n {
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
	}
}

func TestSpreadKeepsMovedReplicasUntilCommit(t *testing.T) {
	h := newSpreadHarness(spreadSvc(3), []string{"", "B", "C"})
	h.rts[""] = newFakeRuntime(0)
	seedReplicas(h.rts[""], 3)
	h.rts["B"] = newFakeRuntime(0)
	h.rts["B"].createErr = errBoom
	c := h.controller()
	_, _ = c.Reconcile(context.Background())
	if got := h.rts[""].count(); got != 3 {
		t.Fatalf("home has %d containers while B is failing, want all 3 kept", got)
	}
	h.rts["B"].createErr = nil
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := h.rts[""].count(); got != 1 {
		t.Errorf("home has %v after the commit, want only replica 0", h.rts[""].names())
	}
}

func TestSpreadCleansNodeDeployedButNeverCommitted(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "B"})
	h.rts["B"] = newFakeRuntime(0)
	h.rts["B"].createErr = errBoom
	tracked := map[string]bool{}
	c := h.controllerWith(func(d *SpreadDeps) {
		d.Track = func(n string) error { tracked[n] = true; return nil }
		d.Untrack = func(n string) { delete(tracked, n) }
		d.Pending = func() []string {
			var out []string
			for n := range tracked {
				out = append(out, n)
			}
			return out
		}
	})
	_, _ = c.Reconcile(context.Background())
	h.planNode = []string{"", "E"}
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if idx, ok := h.builds["B"]; !ok || idx == nil || len(idx) != 0 {
		t.Fatalf("builds[B] = %v, want a cleanup build for the node the failed pass deployed to", h.builds["B"])
	}
}

func TestSpreadTeardownResetsActiveNodes(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "B"})
	var events []string
	c := h.controllerWith(func(d *SpreadDeps) {
		build := d.Build
		d.Begin = func(nodes []string) {
			events = append(events, "begin")
			if nodes == nil {
				events = append(events, "reset")
			}
		}
		d.Build = func(node string, indexes []int, rec DeployRecorder) SpreadSub {
			events = append(events, "build")
			return build(node, indexes, rec)
		}
	})
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	events = nil
	if err := c.Teardown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(events) < 2 || events[0] != "begin" || events[1] != "reset" {
		t.Fatalf("events = %v, want Begin(nil) before any teardown build", events)
	}
}

func TestSpreadPostDeployHookWaitsForEveryNode(t *testing.T) {
	svc := spreadSvc(2)
	svc.Hooks = &store.ServiceHooks{PostDeploy: "echo done"}
	h := newSpreadHarness(svc, []string{"", "B"})
	h.rts[""] = newFakeRuntime(0)
	h.rts["B"] = newFakeRuntime(0)
	h.rts["B"].createErr = errBoom
	c := h.controller()
	_, _ = c.Reconcile(context.Background())
	if n := len(h.rts[""].execCalls); n != 0 {
		t.Fatalf("hook ran %d times before B was proven", n)
	}
	h.rts["B"].createErr = nil
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(h.rts[""].execCalls); n != 1 || len(h.commits) == 0 {
		t.Errorf("hook ran %d times, commits %v, want one run after the commit", n, h.commits)
	}
}

func TestSpreadKeepsOldReleaseReplicasWhenReleaseChangesMidRespread(t *testing.T) {
	svc := spreadSvc(3)
	svc.ReplicaNodes = []string{"", "", ""}
	h := newSpreadHarness(svc, []string{"", "B", "C"})
	h.rts[""] = newFakeRuntime(0)
	for i := range 3 {
		h.rts[""].seed(replicaContainerName("web", "img:v0", "", i), true)
	}
	h.rts["B"] = newFakeRuntime(0)
	h.rts["B"].createErr = errBoom
	_, _ = h.controller().Reconcile(context.Background())
	for _, i := range []int{1, 2} {
		if !slices.Contains(h.rts[""].names(), replicaContainerName("web", "img:v0", "", i)) {
			t.Errorf("home lost old release replica %d before the commit: %v", i, h.rts[""].names())
		}
	}
}

func TestSpreadScaleAndReshuffleKeepsRealHolderReplica(t *testing.T) {
	svc := spreadSvc(3)
	svc.ReplicaNodes = []string{"", "B"}
	h := newSpreadHarness(svc, []string{"", "C", "B"})
	h.rts["B"] = newFakeRuntime(0)
	h.rts["B"].seed(replicaContainerName("web", "img:v1", "", 1), true)
	h.rts["C"] = newFakeRuntime(0)
	h.rts["C"].createErr = errBoom
	_, _ = h.controller().Reconcile(context.Background())
	if !slices.Contains(h.rts["B"].names(), replicaContainerName("web", "img:v1", "", 1)) {
		t.Fatalf("B retired replica 1 before C was ready: %v", h.rts["B"].names())
	}
}

func TestSpreadTrackFailureStopsDeploy(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "B"})
	c := h.controllerWith(func(d *SpreadDeps) {
		d.Track = func(string) error { return errBoom }
	})
	res, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("a failed Track must fail the pass")
	}
	if len(h.builds) != 0 {
		t.Fatalf("builds = %v, want no deploy to any node when the cleanup row was not stored", h.builds)
	}
	if cond := conditionOf(t, res); cond.Status != reconcile.ConditionFalse {
		t.Errorf("condition = %+v, want not ready", cond)
	}
}

func TestSpreadStaleNodeTrackedBeforeCommit(t *testing.T) {
	svc := spreadSvc(2)
	svc.ReplicaNodes = []string{"", "B"}
	h := newSpreadHarness(svc, []string{"", "E"})
	tracked := map[string]bool{}
	var atCommit []string
	c := h.controllerWith(func(d *SpreadDeps) {
		d.Track = func(n string) error { tracked[n] = true; return nil }
		d.Untrack = func(n string) { delete(tracked, n) }
		d.Commit = func(context.Context, string, []string) error {
			for n := range tracked {
				atCommit = append(atCommit, n)
			}
			return errBoom
		}
	})
	_, _ = c.Reconcile(context.Background())
	if !slices.Contains(atCommit, "B") {
		t.Fatalf("tracked at commit = %v, want the dropped node B stored before the placement stops naming it", atCommit)
	}
}

func TestPerNodeServiceFollowsNodeList(t *testing.T) {
	svc := spreadSvc(1)
	svc.Workload = "per-node"
	h := newSpreadHarness(svc, []string{"", "n1"})
	var setErr error
	set := func(_ context.Context, _ string, n int) error { svc.Replicas = n; return setErr }
	pass := func() {
		t.Helper()
		c := h.controllerWith(func(d *SpreadDeps) { d.SetReplicas = set })
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		if n := len(h.commits); n > 0 {
			svc.ReplicaNodes = h.commits[n-1]
		}
	}
	pass()
	if svc.Replicas != 2 || len(h.rts["n1"].names()) != 1 || len(h.rts[""].names()) != 1 {
		t.Fatalf("one replica per node: replicas=%d cp=%v n1=%v", svc.Replicas, h.rts[""].names(), h.rts["n1"].names())
	}

	h.planNode = []string{"", "n1", "n2"} // a node joins
	pass()
	if svc.Replicas != 3 || len(h.rts["n2"].names()) != 1 {
		t.Fatalf("joined node must get a replica: replicas=%d n2=%v", svc.Replicas, h.rts["n2"].names())
	}

	h.planNode = []string{"", "n2"} // n1 drained
	pass()
	if svc.Replicas != 2 || len(h.rts["n1"].names()) != 0 {
		t.Fatalf("drained node must lose its replica: replicas=%d n1=%v", svc.Replicas, h.rts["n1"].names())
	}

	h.planNode = nil // node list unreadable: keep the committed placement
	pass()
	if svc.Replicas != 2 || len(h.rts["n2"].names()) != 1 {
		t.Fatalf("an empty plan must keep replicas: replicas=%d n2=%v", svc.Replicas, h.rts["n2"].names())
	}
}
