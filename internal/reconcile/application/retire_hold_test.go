package application

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// clockedPass runs one reconcile pass at a fake time with a fresh
// controller, as production builds one per pass around a shared tracker.
type clockedPass struct {
	t       *testing.T
	rt      *fakeRuntime
	tracker *DrainTracker
	cfg     deploysafety.Effective
	hold    time.Duration
}

func (p clockedPass) run(at time.Time, desired store.DesiredService) {
	p.t.Helper()
	opts := []Option{
		WithStabilityGate(p.cfg, nil), WithGateRecorder(&fakeGateRecorder{}), WithGateTick(10 * time.Millisecond),
		WithReadyBudget(2 * time.Second), WithDrainTracker(p.tracker), WithPreviousReleaseHold(p.hold),
	}
	c := New("web", &fakeStore{svc: &desired}, p.rt, opts...)
	c.now = func() time.Time { return at }
	if _, err := c.Reconcile(context.Background()); err != nil {
		p.t.Fatalf("Reconcile() at %s error = %v", at.Format(time.TimeOnly), err)
	}
	p.rt.mu.Lock()
	for _, cs := range p.rt.containers {
		if cs.Created.IsZero() {
			cs.Created = at
		}
	}
	p.rt.mu.Unlock()
}

func (p clockedPass) running(name string) bool {
	cs, _ := p.rt.InspectByName(context.Background(), name)
	return cs != nil && cs.Running
}

// A release superseded by a deploy, then by a rollback, is removed once the
// effective hold has elapsed, and not before.
func TestRetire_SupersededReleaseRemovedAfterHold(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	base := deploysafety.Effective{SuccessThreshold: 1, DrainTimeout: 15 * time.Second}
	watched := base
	watched.WatchWindow, watched.AutoRollback = 5*time.Minute, true
	for _, tt := range []struct {
		name     string
		cfg      deploysafety.Effective
		hold     time.Duration
		wantHeld time.Duration
	}{
		{"configured hold", base, 3 * time.Minute, 3 * time.Minute},
		{"auto-rollback watch outlasts the hold", watched, 3 * time.Minute, 5 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt := newFakeRuntime(serverPort(t, srv))
			p := clockedPass{t: t, rt: rt, tracker: NewDrainTracker(), cfg: tt.cfg, hold: tt.hold}
			desired := *gateDesiredTolerant()
			v1, v2 := ContainerName("web", "img:v1", ""), ContainerName("web", "img:v2", "")
			rb := ContainerName("web", "levelrail-rollback/web:dep_1", "")
			for _, name := range []string{v1, v2, rb} {
				rt.setExitState(name, &docker.ExitState{Running: true})
			}
			t0 := time.Now().Truncate(time.Second)

			desired.Image = "img:v1"
			p.run(t0.Add(-time.Hour), desired)
			desired.Image = "img:v2"
			p.run(t0, desired)
			p.run(t0.Add(tt.wantHeld-time.Second), desired)
			if !p.running(v1) {
				t.Fatalf("v1 removed before its hold of %s ended", tt.wantHeld)
			}
			p.run(t0.Add(tt.wantHeld+time.Second), desired)
			if cs, _ := rt.InspectByName(context.Background(), v1); cs != nil {
				t.Fatalf("v1 = %+v after the hold, want it removed", cs)
			}

			r0 := t0.Add(time.Hour)
			desired.Image = "levelrail-rollback/web:dep_1"
			p.run(r0, desired)
			p.run(r0.Add(tt.wantHeld-time.Second), desired)
			if !p.running(v2) {
				t.Fatalf("v2 removed before its hold of %s after the rollback", tt.wantHeld)
			}
			p.run(r0.Add(tt.wantHeld+time.Second), desired)
			if cs, _ := rt.InspectByName(context.Background(), v2); cs != nil {
				t.Fatalf("v2 = %+v after the rollback hold, want it removed", cs)
			}
			if !p.running(rb) {
				t.Fatal("rollback release not running")
			}
		})
	}
}

// R1: with three overlapping deploys, v1 drains from when v2 took traffic
// (T+90s), not from v2's creation (T), so v3's cutover at T+100s keeps it.
func TestRetire_OverlappingCutoversDrainFromTrafficMove(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	rt := newFakeRuntime(serverPort(t, srv))
	drain := time.Minute
	p := clockedPass{t: t, rt: rt, tracker: NewDrainTracker(), cfg: deploysafety.Effective{SuccessThreshold: 1, DrainTimeout: drain}}
	desired := *gateDesiredTolerant()
	v1, v2, v3 := ContainerName("web", "img:v1", ""), ContainerName("web", "img:v2", ""), ContainerName("web", "img:v3", "")
	for _, name := range []string{v1, v2, v3} {
		rt.setExitState(name, &docker.ExitState{Running: true})
	}
	t0 := time.Now().Truncate(time.Second)
	seedAt := func(name string, at time.Time) {
		rt.seed(name, true)
		rt.containers[name].Created = at
	}

	desired.Image = "img:v1"
	p.run(t0.Add(-time.Hour), desired)
	seedAt(v2, t0)
	desired.Image = "img:v2"
	p.run(t0.Add(90*time.Second), desired)
	seedAt(v3, t0.Add(95*time.Second))
	desired.Image = "img:v3"
	cut := t0.Add(100 * time.Second)
	p.run(cut, desired)
	if !p.running(v1) {
		t.Fatal("v1 cut at the v3 cutover, inside its own drain from the v2 cutover")
	}
	p.run(t0.Add(90*time.Second+drain-5*time.Second), desired)
	if !p.running(v1) || !p.running(v2) {
		t.Fatalf("v1 running = %v, v2 running = %v, want both still draining", p.running(v1), p.running(v2))
	}
	p.run(t0.Add(90*time.Second+drain+time.Second), desired)
	if cs, _ := rt.InspectByName(context.Background(), v1); cs != nil {
		t.Fatalf("v1 = %+v after its drain, want it removed", cs)
	}
	if !p.running(v2) {
		t.Fatal("v2 removed inside its own drain")
	}
}

// R2: a plain scale-down creates nothing and moves no traffic between
// releases, yet the removed replica still drains before it is stopped.
func TestRetire_ScaleDownDrainsSurplusReplica(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	rt := newFakeRuntime(serverPort(t, srv))
	drain := time.Minute
	p := clockedPass{t: t, rt: rt, tracker: NewDrainTracker(), cfg: deploysafety.Effective{SuccessThreshold: 1, DrainTimeout: drain}, hold: 3 * time.Minute}
	desired := *gateDesiredTolerant()
	base, extra := ReplicaContainerName("web", desired.Image, "", 0), ReplicaContainerName("web", desired.Image, "", 1)
	t0 := time.Now().Truncate(time.Second)
	for _, name := range []string{base, extra} {
		rt.seed(name, true)
		rt.setExitState(name, &docker.ExitState{Running: true})
		rt.containers[name].Created = t0.Add(-time.Hour)
	}

	desired.Replicas = 2
	p.run(t0, desired)
	desired.Replicas = 1
	p.run(t0.Add(time.Second), desired)
	p.run(t0.Add(drain-time.Second), desired)
	if !p.running(extra) {
		t.Fatal("surplus replica stopped before its drain")
	}
	p.run(t0.Add(time.Second+drain+time.Second), desired)
	if cs, _ := rt.InspectByName(context.Background(), extra); cs != nil {
		t.Fatalf("surplus replica = %+v after its drain, want it removed", cs)
	}
	if !p.running(base) {
		t.Fatal("serving replica removed")
	}
}

// The successor is labeled with the release it replaced, and the label does
// not make a settled pass recreate anything.
func TestCreate_LabelsSupersededRelease(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	cfg := deploysafety.Effective{SuccessThreshold: 1, DrainTimeout: 15 * time.Second}
	rt := newFakeRuntime(serverPort(t, srv))
	p := clockedPass{t: t, rt: rt, tracker: NewDrainTracker(), cfg: cfg, hold: 3 * time.Minute}
	desired := *gateDesiredTolerant()
	v1, v2 := ContainerName("web", "img:v1", ""), ContainerName("web", "img:v2", "")
	for _, name := range []string{v1, v2} {
		rt.setExitState(name, &docker.ExitState{Running: true})
	}
	t0 := time.Now().Truncate(time.Second)
	desired.Image = "img:v1"
	p.run(t0.Add(-time.Hour), desired)
	desired.Image = "img:v2"
	p.run(t0, desired)
	if got := rt.containers[v1].Labels[appspec.SupersedesLabelKey]; got != "" {
		t.Fatalf("first release supersedes label = %q, want none", got)
	}
	if got := rt.containers[v2].Labels[appspec.SupersedesLabelKey]; got != releaseOf(v1) {
		t.Fatalf("successor supersedes label = %q, want %q", got, releaseOf(v1))
	}
	creates := rt.createCalls
	p.run(t0.Add(time.Second), desired)
	if rt.createCalls != creates {
		t.Fatalf("settled pass created %d containers, want 0", rt.createCalls-creates)
	}
}
