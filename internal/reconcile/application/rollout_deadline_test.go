package application

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/rolloutpolicy"
	"github.com/glincker/levelrail/internal/store"
)

func TestRollout_ProgressDeadlineFailsAndKeepsOldRelease(t *testing.T) {
	t.Setenv(rolloutpolicy.EnvMaxSurge, "1")
	t.Setenv(rolloutpolicy.EnvProgressDeadline, "1m")
	rolloutpolicy.Record("deadlinesvc", rolloutpolicy.Progress{
		Active: true, Phase: rolloutpolicy.PhaseRolling, StartedAt: time.Now().Add(-time.Hour),
		Release: replicaContainerName("deadlinesvc", "img:v2", "", 0),
	})
	rt := newFakeRuntime(0)
	rt.seed(replicaContainerName("deadlinesvc", "img:v1", "", 0), true)
	rt.seed(replicaContainerName("deadlinesvc", "img:v1", "", 1), true)
	desired := &store.DesiredService{Name: "deadlinesvc", Image: "img:v2", Port: 80, Strategy: "rolling", Replicas: 2}
	c := New("deadlinesvc", &fakeStore{svc: desired}, rt)

	res, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the deadline failure")
	}
	if len(res.Conditions) == 0 || res.Conditions[0].Reason != deploysafety.ReasonProgressDeadline {
		t.Fatalf("conditions = %+v, want %s", res.Conditions, deploysafety.ReasonProgressDeadline)
	}
	if rt.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0: no new replica after the deadline", rt.createCalls)
	}
	if p, _ := rolloutpolicy.Lookup("deadlinesvc"); p.Phase != rolloutpolicy.PhaseFailed || p.Active {
		t.Fatalf("progress = %+v, want failed and inactive", p)
	}
	// The next pass must not start the blocked release on a fresh clock.
	res, err = c.Reconcile(context.Background())
	if err != nil || rt.createCalls != 0 {
		t.Fatalf("second pass err %v creates %d, want no error and no new replica", err, rt.createCalls)
	}
	if len(res.Conditions) == 0 || res.Conditions[0].Reason != deploysafety.ReasonProgressDeadline {
		t.Fatalf("second pass conditions = %+v, want %s", res.Conditions, deploysafety.ReasonProgressDeadline)
	}
}

func TestRollout_NewImageStartsAFreshDeadlineClock(t *testing.T) {
	t.Setenv(rolloutpolicy.EnvMaxSurge, "1")
	t.Setenv(rolloutpolicy.EnvProgressDeadline, "1m")
	rolloutpolicy.Record("freshclocksvc", rolloutpolicy.Progress{
		Active: true, Phase: rolloutpolicy.PhaseRolling, StartedAt: time.Now().Add(-time.Hour),
		Release: replicaContainerName("freshclocksvc", "img:v2", "", 0),
	})
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "freshclocksvc", Image: "img:v3", Port: 80, Strategy: "rolling", Replicas: 1}
	c := New("freshclocksvc", &fakeStore{svc: desired}, rt)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v, want v3 to start on its own clock", err)
	}
	if rt.count() != 1 {
		t.Fatalf("containers = %d, want 1", rt.count())
	}
}

func TestRollout_PausedTimeIsNotCounted(t *testing.T) {
	t.Setenv(rolloutpolicy.EnvMaxSurge, "1")
	t.Setenv(rolloutpolicy.EnvProgressDeadline, "10m")
	start := time.Now()
	release := replicaContainerName("pausedsvc", "img:v2", "", 0)
	rolloutpolicy.Record("pausedsvc", rolloutpolicy.Progress{
		Active: true, Phase: rolloutpolicy.PhasePaused, Paused: true, StartedAt: start.Add(-time.Hour),
		PausedAt: start.Add(-55 * time.Minute), Release: release,
	})
	rt := newFakeRuntime(0)
	rt.seed(release, true)
	desired := &store.DesiredService{Name: "pausedsvc", Image: "img:v2", Port: 80, Strategy: "rolling", Replicas: 2}
	c := New("pausedsvc", &fakeStore{svc: desired}, rt)
	c.now = func() time.Time { return start }
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v, want 5 active minutes to stay inside a 10m deadline", err)
	}
	if rt.count() < 2 {
		t.Fatalf("containers = %d, want the second wave started", rt.count())
	}
}

type deadlinePolicyStore struct {
	fakeStore
	pol store.RolloutPolicy
}

func (p *deadlinePolicyStore) GetRolloutPolicy(context.Context, string) (store.RolloutPolicy, bool, error) {
	return p.pol, true, nil
}

func TestRolloutFor_CopiesPerAppDeadlineAndMinReady(t *testing.T) {
	t.Setenv(rolloutpolicy.EnvProgressDeadline, "")
	t.Setenv(rolloutpolicy.EnvMinReady, "")
	ps := &deadlinePolicyStore{pol: store.RolloutPolicy{MaxSurge: "1", ProgressDeadline: "7m", MinReady: "20s"}}
	c := New("polsvc", ps, newFakeRuntime(0))
	res := c.rolloutFor(context.Background(), 3)
	if res.ProgressDeadline != 7*time.Minute || res.MinReady != 20*time.Second {
		t.Fatalf("resolved = %+v, want the app's own 7m deadline and 20s min ready", res)
	}
}

func TestEffectiveReadyBudget_StartupGateGetsItsFailureWindow(t *testing.T) {
	c := New("budgetsvc", &fakeStore{}, newFakeRuntime(0), WithReadyBudget(30*time.Second))
	startup := &store.ServiceProbe{TCP: true, Interval: 10 * time.Second, Failures: 60}
	desired := &store.DesiredService{Name: "budgetsvc", Port: 80, Health: &store.ServiceHealth{Startup: startup}}
	if got := c.effectiveReadyBudget(desired); got != 10*time.Minute {
		t.Fatalf("budget = %s, want interval times failures, 10m", got)
	}
	desired.Health.Readiness = &store.ServiceProbe{TCP: true}
	if got := c.effectiveReadyBudget(desired); got != 30*time.Second {
		t.Fatalf("with a readiness probe the budget = %s, want 30s", got)
	}
}

func TestRollout_MinReadyRequeuesInsteadOfSleeping(t *testing.T) {
	t.Setenv(rolloutpolicy.EnvMaxSurge, "1")
	t.Setenv(rolloutpolicy.EnvMinReady, "1h")
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "minreadysvc", Image: "img:v1", Port: 80, Strategy: "rolling", Replicas: 2}
	c := New("minreadysvc", &fakeStore{svc: desired}, rt)
	now := time.Now()
	c.now = func() time.Time { return now }

	begin := time.Now()
	res, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if took := time.Since(begin); took > 30*time.Second {
		t.Fatalf("pass took %s, it must not sleep for min ready", took)
	}
	if res.RequeueAfter != time.Hour || rt.count() != 1 {
		t.Fatalf("requeue %s containers %d, want a 1h requeue after the first wave only", res.RequeueAfter, rt.count())
	}
	now = now.Add(30 * time.Minute)
	if res, _ = c.Reconcile(context.Background()); res.RequeueAfter != 30*time.Minute || rt.count() != 1 {
		t.Fatalf("halfway: requeue %s containers %d, want 30m left and still one wave", res.RequeueAfter, rt.count())
	}
	now = now.Add(31 * time.Minute)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("after min ready: %v", err)
	}
	if rt.count() != 2 {
		t.Fatalf("containers = %d, want the second wave once min ready passed", rt.count())
	}
}

// slowInspectRuntime is a node whose lookups time out while the rest of it works.
type slowInspectRuntime struct{ *fakeRuntime }

func (s slowInspectRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return nil, fmt.Errorf("inspect: %w", docker.ErrNodeSlow)
}

func TestRollout_SlowNodeNeverFailsTheRollout(t *testing.T) {
	t.Setenv(rolloutpolicy.EnvMaxSurge, "1")
	t.Setenv(rolloutpolicy.EnvProgressDeadline, "1m")
	rt := newFakeRuntime(0)
	rt.seed(replicaContainerName("slownodesvc", "img:v1", "", 0), true)
	desired := &store.DesiredService{Name: "slownodesvc", Image: "img:v2", Port: 80, Strategy: "rolling", Replicas: 2}
	c := New("slownodesvc", &fakeStore{svc: desired}, slowInspectRuntime{rt})
	res, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want a wait, not a failure", err)
	}
	if len(res.Conditions) == 0 || res.Conditions[0].Reason != reasonNodeSlow {
		t.Fatalf("conditions = %+v, want %s", res.Conditions, reasonNodeSlow)
	}
	if p, ok := rolloutpolicy.Lookup("slownodesvc"); ok && p.Phase == rolloutpolicy.PhaseFailed {
		t.Fatalf("progress = %+v, want not failed", p)
	}
}

// onceSlowRuntime times out the next lookup of one name, then answers again.
type onceSlowRuntime struct {
	*fakeRuntime
	name string
	slow bool
}

func (s *onceSlowRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	if s.slow && name == s.name {
		s.slow = false
		return nil, fmt.Errorf("inspect: %w", docker.ErrNodeSlow)
	}
	return s.fakeRuntime.InspectByName(ctx, name)
}

// A slow lookup at the wave boundary must wait as NodeSlow, never count as
// "nothing missing" and walk past the min ready gate.
func TestRollout_SlowLookupNeverSkipsMinReadyGate(t *testing.T) {
	t.Setenv(rolloutpolicy.EnvMaxSurge, "1")
	t.Setenv(rolloutpolicy.EnvMinReady, "1h")
	rt := &onceSlowRuntime{fakeRuntime: newFakeRuntime(0), name: replicaContainerName("gatesvc", "img:v1", "", 1)}
	desired := &store.DesiredService{Name: "gatesvc", Image: "img:v1", Port: 80, Strategy: "rolling", Replicas: 2}
	c := New("gatesvc", &fakeStore{svc: desired}, rt)
	now := time.Now()
	c.now = func() time.Time { return now }
	if _, err := c.Reconcile(context.Background()); err != nil || rt.count() != 1 {
		t.Fatalf("first pass: err=%v containers=%d, want one wave", err, rt.count())
	}
	rt.slow = true
	res, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want a wait", err)
	}
	if len(res.Conditions) == 0 || res.Conditions[0].Reason != reasonNodeSlow {
		t.Fatalf("conditions = %+v, want %s", res.Conditions, reasonNodeSlow)
	}
	if rt.count() != 1 {
		t.Fatalf("containers = %d, want the second wave held by the min ready gate", rt.count())
	}
}
